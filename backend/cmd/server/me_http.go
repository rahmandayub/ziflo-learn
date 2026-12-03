package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/catalog"
)

// Preferences HTTP handlers: GET/PUT /me/preferences (design §7).
// Body cap: 8 KiB for PUT.

// prefsBodyCapBytes bounds preference upsert bodies (design §7).
const prefsBodyCapBytes = 8 * 1024

// correctionsBulkBodyCapBytes bounds the bulk migration PUT (design §7:
// body ≤ 1 MiB, at most 200 items per request).
const correctionsBulkBodyCapBytes = 1 * 1024 * 1024

// correctionSingleBodyCapBytes bounds the single-item POST (design §7:
// body ≤ 16 KiB, like register/login).
const correctionSingleBodyCapBytes = 16 * 1024

// reauthWindow is the maximum age of sessions.authenticated_at for a
// sensitive action (design §7): DELETE /me/account. Sliding expiry never
// refreshes authenticated_at, so a stale session cannot delete an account.
const reauthWindow = 10 * time.Minute

// deleteAccountRequest is the optional password re-confirmation body. It is
// ignored for Google-only accounts, which rely on the fresh-login check.
type deleteAccountRequest struct {
	Password string `json:"password"`
}

// correctionJSON is the wire shape for one correction. ID and SavedAt are
// server-assigned (accepted on input but ignored); Extra defaults to '{}'.
type correctionJSON struct {
	ID            string          `json:"id,omitempty"`
	Original      string          `json:"original"`
	Corrected     string          `json:"corrected"`
	Explanation   string          `json:"explanation,omitempty"`
	ExplanationID string          `json:"explanation_id,omitempty"`
	Category      string          `json:"category,omitempty"`
	Extra         json.RawMessage `json:"extra,omitempty"`
	SavedAt       time.Time       `json:"saved_at,omitempty"`
}

type correctionsListJSON struct {
	Corrections []correctionJSON `json:"corrections"`
}

func toCorrectionJSON(c auth.Correction) correctionJSON {
	return correctionJSON{
		ID:            c.ID.String(),
		Original:      c.Original,
		Corrected:     c.Corrected,
		Explanation:   c.Explanation,
		ExplanationID: c.ExplanationID,
		Category:      c.Category,
		Extra:         c.Extra,
		SavedAt:       c.SavedAt,
	}
}

func fromCorrectionJSON(j correctionJSON) auth.Correction {
	return auth.Correction{
		Original:      j.Original,
		Corrected:     j.Corrected,
		Explanation:   j.Explanation,
		ExplanationID: j.ExplanationID,
		Category:      j.Category,
		Extra:         j.Extra,
	}
}

// correctionError maps store errors to the design §7 status/code pairs:
// 409 already_migrated (second bulk PUT), 409 correction_limit (cap),
// 400 validation_failed (Go validation), 404 for missing rows.
func correctionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrAlreadyMigrated):
		httpError(w, http.StatusConflict, "already_migrated", "corrections already migrated")
	case errors.Is(err, auth.ErrCorrectionLimit):
		httpError(w, http.StatusConflict, "correction_limit", "correction limit reached")
	case errors.Is(err, auth.ErrInvalidCorrection):
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid correction")
	case errors.Is(err, auth.ErrNotFound):
		httpError(w, http.StatusNotFound, "not_found", "correction not found")
	default:
		log.Printf("[AUTH] corrections: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
	}
}

// handleListCorrections returns all corrections for the caller, newest
// first. An empty list encodes as [] (never null).
func (d *appDeps) handleListCorrections(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	items, err := d.store.ListCorrections(r.Context(), sess.UserID)
	if err != nil {
		correctionError(w, err)
		return
	}
	out := make([]correctionJSON, 0, len(items))
	for _, c := range items {
		out = append(out, toCorrectionJSON(c))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(correctionsListJSON{Corrections: out})
}

// handlePutCorrections is the one-shot bulk migration upload
// ({"items": [...]}, max 200 per request, body ≤ 1 MiB). It answers the
// fresh server list; a second upload is 409 already_migrated.
func (d *appDeps) handlePutCorrections(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	var req struct {
		Items []correctionJSON `json:"items"`
	}
	if !decodeJSON(w, r, correctionsBulkBodyCapBytes, &req) {
		return
	}
	items := make([]auth.Correction, 0, len(req.Items))
	for _, j := range req.Items {
		items = append(items, fromCorrectionJSON(j))
	}
	if err := d.store.MigrateCorrections(r.Context(), sess.UserID, items); err != nil {
		correctionError(w, err)
		return
	}
	items2, err := d.store.ListCorrections(r.Context(), sess.UserID)
	if err != nil {
		correctionError(w, err)
		return
	}
	out := make([]correctionJSON, 0, len(items2))
	for _, c := range items2 {
		out = append(out, toCorrectionJSON(c))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(correctionsListJSON{Corrections: out})
}

// handlePostCorrection upserts one correction (idempotent on the hash key)
// and ignores the migration marker, so post-login sync always lands.
func (d *appDeps) handlePostCorrection(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	var req correctionJSON
	if !decodeJSON(w, r, correctionSingleBodyCapBytes, &req) {
		return
	}
	stored, err := d.store.UpsertCorrection(r.Context(), sess.UserID, fromCorrectionJSON(req))
	if err != nil {
		correctionError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(toCorrectionJSON(stored))
}

// handleDeleteCorrection deletes one correction (forward-only). A missing
// id (or another user's id) is 404.
func (d *appDeps) handleDeleteCorrection(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid correction id")
		return
	}
	if err := d.store.DeleteCorrection(r.Context(), sess.UserID, id); err != nil {
		correctionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteAccount implements PDPA-style self-service deletion (design §7).
// Confirmation is two-part: the session's authenticated_at must be fresh
// (never refreshed by sliding expiry), and a password-bearing account must
// re-confirm its password through the SAME per-IP + per-(IP,email) limiter and
// argon2 semaphore as login, so a stolen session is not an unthrottled oracle.
// Google-only accounts rely on the fresh-login check alone. All live WS of the
// user are force-closed before the row disappears (CloseByUser, design §8);
// cascades wipe sessions/preferences/corrections/call_usage, and any late
// heartbeat/refund against the gone row is logged and ignored by the WS gate.
func (d *appDeps) handleDeleteAccount(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	if time.Now().UTC().Sub(sess.AuthenticatedAt) > reauthWindow {
		httpError(w, http.StatusForbidden, "reauth_required", "sign in again to delete your account")
		return
	}
	user, err := d.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		log.Printf("[AUTH] delete account user lookup: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	if user.HasPassword {
		ip := auth.ClientIP(r, d.trusted)
		if d.limiter != nil && !d.limiter.Allow(ip) {
			rateLimited(w)
			return
		}
		var req deleteAccountRequest
		if !decodeJSON(w, r, authBodyCapBytes, &req) {
			return
		}
		if d.limiter != nil && !d.limiter.AllowLogin(ip, user.Email) {
			rateLimited(w)
			return
		}
		if d.sem != nil {
			if err := d.sem.Acquire(r.Context()); err != nil {
				rateLimited(w)
				return
			}
			defer d.sem.Release()
		}
		hash, err := d.store.GetPasswordHash(r.Context(), sess.UserID)
		if err != nil {
			log.Printf("[AUTH] delete account password hash: %v", err)
			httpError(w, http.StatusInternalServerError, "internal", "request failed")
			return
		}
		if hash == "" || !auth.VerifyPassword(hash, req.Password) {
			httpError(w, http.StatusUnauthorized, "invalid_credentials", "invalid password")
			return
		}
		if d.limiter != nil {
			d.limiter.RecordLoginSuccess(ip, user.Email)
		}
	}
	// Force-close every live WS of the user first (design §8). The gate's
	// heartbeat/refund goroutines observe the gone account and stop quietly.
	if d.resumeStore != nil {
		d.resumeStore.Delete(sess.UserID)
	}
	if d.live != nil {
		d.live.CloseByUser(sess.UserID)
	}
	if err := d.store.DeleteUser(r.Context(), sess.UserID); err != nil {
		log.Printf("[AUTH] delete account: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "account deletion failed")
		return
	}
	d.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// handleGetUsage is the single usage source (design §7): the pre-flight and
// the call screen read {callActive, callsLeft, minutesLeft, dailyCalls,
// dailyMinutes} here before opening the socket. The day is pinned to the
// current UTC calendar day; CallActive is overlaid from the live-call
// registry (the store has no liveness signal). Lightly per-user rate limited
// (Task 6 Limiter.AllowUser: 10/min) since the FE calls it on every Start.
func (d *appDeps) handleGetUsage(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	if d.limiter != nil && !d.limiter.AllowUser(sess.UserID) {
		rateLimited(w)
		return
	}
	usage, err := d.store.Usage(r.Context(), sess.UserID, time.Now().UTC(),
		d.cfg.DailyCallsPerUser, d.cfg.DailyCallMinutes)
	if err != nil {
		log.Printf("[AUTH] usage read: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	if d.live != nil {
		usage.CallActive = d.live.IsActive(sess.UserID)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(usage)
}

// handleGetPreferences returns the caller's current preferences, or the
// column defaults when the user never saved any.
func (d *appDeps) handleGetPreferences(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	user, err := d.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		log.Printf("[AUTH] preferences lookup user: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	prefs, err := d.store.GetPreferences(r.Context(), user.ID)
	if err != nil {
		log.Printf("[AUTH] preferences read: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(mePreferencesJSON{
		TargetLanguage:   prefs.TargetLanguage,
		Level:            prefs.Level,
		Accent:           prefs.Accent,
		Voice:            prefs.Voice,
		Character:        prefs.Character,
		StyleSuggestions: prefs.StyleSuggestions,
	})
}

// handlePutPreferences validates the body against the server allowlists and
// upserts the caller's preference row.
func (d *appDeps) handlePutPreferences(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	user, err := d.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		log.Printf("[AUTH] preferences lookup user: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	var req mePreferencesJSON
	if !decodeJSON(w, r, prefsBodyCapBytes, &req) {
		return
	}
	charName := req.Character
	accent := req.Accent
	if charName == "" && req.Persona != "" {
		charName, accent = catalog.MigrateLegacyPersona(req.Persona, req.Voice)
	}
	if accent == "" {
		accent = catalog.DefaultAccent
	}
	prefs := auth.Preferences{
		TargetLanguage:   req.TargetLanguage,
		Level:            req.Level,
		Accent:           accent,
		Voice:            req.Voice,
		Character:        charName,
		StyleSuggestions: req.StyleSuggestions,
	}
	if err := auth.ValidatePreferences(prefs); err != nil {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid preferences")
		return
	}
	stored, err := d.store.UpsertPreferences(r.Context(), user.ID, prefs)
	if err != nil {
		log.Printf("[AUTH] preferences upsert: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(mePreferencesJSON{
		TargetLanguage:   stored.TargetLanguage,
		Level:            stored.Level,
		Accent:           stored.Accent,
		Voice:            stored.Voice,
		Character:        stored.Character,
		StyleSuggestions: stored.StyleSuggestions,
	})
}
