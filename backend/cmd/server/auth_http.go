package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
)

// Session-auth HTTP handlers: register, login, logout, me (design §7).
// Body caps: 16 KiB for register/login.

// authBodyCapBytes bounds register/login request bodies (design §7).
const authBodyCapBytes = 16 * 1024

// dummyVerify burns one argon2id pass for unknown-email and Google-only
// logins so neither existence nor provider leaks through timing. It is a
// package-level variable (not a direct call) so tests can observe the code
// path with a counting stub.
var dummyVerify = auth.DummyVerify

// sessionCookieName is the single server-side reader of the session cookie
// name rule; auth.SessionCookieName is the source of truth shared with the
// OAuth callback, which must set the same cookie or the login breaks.
func sessionCookieName(cfg *config.Config) string {
	return auth.SessionCookieName(cfg.CookieSecure)
}

// setSessionCookie writes the session cookie: HttpOnly, SameSite=Lax
// always; Secure follows ZIFLO_COOKIE_SECURE (never inferred from TLS,
// which reverse proxies hide).
func (d *appDeps) setSessionCookie(w http.ResponseWriter, raw string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(d.cfg),
		Value:    raw,
		Path:     "/",
		MaxAge:   30 * 24 * 3600,
		Expires:  time.Now().UTC().Add(30 * 24 * time.Hour),
		HttpOnly: true,
		Secure:   d.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// clearSessionCookie expires the session cookie with the same name, path,
// and Secure attributes it was set with, so the browser actually drops it.
func (d *appDeps) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(d.cfg),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   d.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// requireSession resolves the session cookie to an auth.Session. Missing,
// unknown, expired, or revoked tokens all read as 401 auth_required (never
// distinguished, so session existence is not leaked).
func (d *appDeps) requireSession(next func(http.ResponseWriter, *http.Request, auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.store == nil {
			httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
			return
		}
		c, err := r.Cookie(sessionCookieName(d.cfg))
		if err != nil || c.Value == "" {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		sess, err := d.store.LookupSession(r.Context(), c.Value, time.Now().UTC())
		if err != nil {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		next(w, r, *sess)
	}
}

// validEmail is a shape check only: deliverability is out of scope without
// email verification (design §14).
func validEmail(email string) bool {
	if len(email) < 3 || len(email) > 254 {
		return false
	}
	if strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	parts := strings.Split(email, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	if !strings.Contains(parts[1], ".") {
		return false
	}
	return true
}

type meUserJSON struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

type mePreferencesJSON struct {
	TargetLanguage   string `json:"target_language"`
	Level            string `json:"level"`
	Accent           string `json:"accent"`
	Voice            string `json:"voice"`
	Character        string `json:"character"`
	Persona          string `json:"persona,omitempty"`
	StyleSuggestions bool   `json:"style_suggestions"`
}

type meResponse struct {
	User        meUserJSON        `json:"user"`
	Preferences mePreferencesJSON `json:"preferences"`
	HasGoogle   bool              `json:"hasGoogle"`
	HasPassword bool              `json:"hasPassword"`
	// EmailVerified drives the "confirm your email" banner and, with a mailer
	// configured, the call gate.
	EmailVerified       bool `json:"email_verified"`
	CorrectionsMigrated bool `json:"correctionsMigrated"`
	// HasAPIKey gates the call button in the browser: pure BYOK means a call
	// cannot start without a stored key, so the client must know before it
	// dials. The key itself is never part of this payload.
	HasAPIKey bool `json:"has_api_key"`
}

// mePayload builds the identity payload for user: identity fields,
// preferences (defaults when the user never saved any), provider flags,
// and the one-shot migration marker.
func (d *appDeps) mePayload(ctx context.Context, user *auth.User) (*meResponse, error) {
	prefs, err := d.store.GetPreferences(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	migrated, err := d.store.IsCorrectionsMigrated(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	keyMeta, err := d.store.GetUserAPIKeyMeta(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := &meResponse{
		HasGoogle:           user.HasGoogle,
		HasPassword:         user.HasPassword,
		EmailVerified:       user.EmailVerified,
		CorrectionsMigrated: migrated,
		HasAPIKey:           keyMeta.HasKey,
	}
	out.User.ID = user.ID.String()
	out.User.Email = user.Email
	out.User.Name = user.Name
	out.User.AvatarURL = user.AvatarURL
	out.Preferences.TargetLanguage = prefs.TargetLanguage
	out.Preferences.Level = prefs.Level
	out.Preferences.Accent = prefs.Accent
	out.Preferences.Voice = prefs.Voice
	out.Preferences.Character = prefs.Character
	out.Preferences.StyleSuggestions = prefs.StyleSuggestions
	return out, nil
}

func (d *appDeps) handleRegister(w http.ResponseWriter, r *http.Request) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	// Rate limits run before any body work: per-IP 10/min over all attempts,
	// then the per-IP register N/hour bucket. Both consume on every call.
	ip := auth.ClientIP(r, d.trusted)
	if d.limiter != nil {
		if !d.limiter.Allow(ip) {
			rateLimited(w)
			return
		}
		if !d.limiter.AllowRegister(ip) {
			rateLimited(w)
			return
		}
	}
	// Argon2id is CPU/memory-hungry: at most 4 concurrent hash calls,
	// excess demand is 429, never an unbounded queue.
	if d.sem != nil {
		if err := d.sem.Acquire(r.Context()); err != nil {
			rateLimited(w)
			return
		}
		defer d.sem.Release()
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if !decodeJSON(w, r, authBodyCapBytes, &req) {
		return
	}
	email := strings.TrimSpace(req.Email)
	name := strings.TrimSpace(req.Name)
	if !validEmail(email) {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid email or password")
		return
	}
	if n := utf8.RuneCountInString(req.Password); n < 10 || n > 128 {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid email or password")
		return
	}
	if utf8.RuneCountInString(name) > 100 {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid name")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		log.Printf("[AUTH] hash password: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "registration failed")
		return
	}
	user, err := d.store.CreateUser(r.Context(), email, hash, name)
	if err != nil {
		if errors.Is(err, auth.ErrDuplicateEmail) {
			// Generic on purpose: without email verification the
			// duplicate-email response is an accepted trade-off
			// (design §14) and must not differ from validation.
			// A concurrent-registration race loser maps here too
			// (unique violation -> ErrDuplicateEmail), never 500.
			httpError(w, http.StatusBadRequest, "validation_failed", "invalid email or password")
			return
		}
		log.Printf("[AUTH] create user: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "registration failed")
		return
	}
	d.finishAuth(w, r, user, http.StatusCreated)
	// After the response: the user must not wait on the mail server, and a
	// failed send is recoverable through the resend endpoint.
	d.sendVerificationEmailAsync(user)
}

func (d *appDeps) handleLogin(w http.ResponseWriter, r *http.Request) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	// Per-IP 10/min over all attempts, checked before any body work.
	ip := auth.ClientIP(r, d.trusted)
	if d.limiter != nil && !d.limiter.Allow(ip) {
		rateLimited(w)
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, authBodyCapBytes, &req) {
		return
	}
	email := strings.TrimSpace(req.Email)
	if !validEmail(email) || req.Password == "" {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid email or password")
		return
	}
	// Per-(IP,email) 5/15min over FAILED logins only: checked before the
	// argon2 pass so a locked pair is rejected without burning CPU. The slot
	// is consumed optimistically and cleared by RecordLoginSuccess below, so
	// net effect counts failures, never successes.
	if d.limiter != nil && !d.limiter.AllowLogin(ip, email) {
		rateLimited(w)
		return
	}
	// Argon2id is CPU/memory-hungry (including the dummy pass for unknown
	// emails): at most 4 concurrent verifies, excess demand is 429.
	if d.sem != nil {
		if err := d.sem.Acquire(r.Context()); err != nil {
			rateLimited(w)
			return
		}
		defer d.sem.Release()
	}
	const invalid = "invalid email or password"
	user, err := d.store.GetUserByEmail(r.Context(), email)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			dummyVerify(req.Password)
			httpError(w, http.StatusUnauthorized, "invalid_credentials", invalid)
			return
		}
		log.Printf("[AUTH] lookup user: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "login failed")
		return
	}
	hash, err := d.store.GetPasswordHash(r.Context(), user.ID)
	if err != nil {
		log.Printf("[AUTH] read password hash: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "login failed")
		return
	}
	if hash == "" {
		// Google-only account: same cost, same response as unknown
		// email, so the provider is not leaked.
		dummyVerify(req.Password)
		httpError(w, http.StatusUnauthorized, "invalid_credentials", invalid)
		return
	}
	if !auth.VerifyPassword(hash, req.Password) {
		httpError(w, http.StatusUnauthorized, "invalid_credentials", invalid)
		return
	}
	// Proven login: wipe the pair's failure history so successes never
	// accumulate toward a lockout.
	if d.limiter != nil {
		d.limiter.RecordLoginSuccess(ip, email)
	}
	d.finishAuth(w, r, user, http.StatusOK)
}

// finishAuth mints a session, sets the cookie, and writes the identity
// payload with the given status (201 register, 200 login).
func (d *appDeps) finishAuth(w http.ResponseWriter, r *http.Request, user *auth.User, status int) {
	raw, _, err := d.store.CreateSession(r.Context(), user.ID, time.Now().UTC())
	if err != nil {
		log.Printf("[AUTH] create session: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "authentication failed")
		return
	}
	payload, err := d.mePayload(r.Context(), user)
	if err != nil {
		log.Printf("[AUTH] identity payload: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "authentication failed")
		return
	}
	d.setSessionCookie(w, raw)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (d *appDeps) handleLogout(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	// Revocation is idempotent (an already-cleaned session is still a
	// successful logout), so a revoke error never changes the outcome:
	// the cookie is cleared and the client is out either way.
	if err := d.store.RevokeSession(r.Context(), sess.ID); err != nil {
		log.Printf("[AUTH] revoke session: %v", err)
	}
	// Logout closes only the WS owned by this session (design §8): other
	// devices of the same user keep their calls. Account linking and
	// DELETE /me/account close every WS of the user instead (CloseByUser).
	if d.live != nil {
		d.live.CloseBySession(sess.ID)
	}
	d.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (d *appDeps) handleMe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	user, err := d.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			httpError(w, http.StatusUnauthorized, "auth_required", "authentication required")
			return
		}
		log.Printf("[AUTH] me lookup user: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	payload, err := d.mePayload(r.Context(), user)
	if err != nil {
		log.Printf("[AUTH] me payload: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// handleGoogleStart delegates to the OAuth handler: server-side one-time
// state, PKCE S256, state-only cookie, redirect to Google. Unconfigured
// Google env vars answer 503 oauth_not_configured (email+password unaffected).
func (d *appDeps) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if d.oauth == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	d.oauth.Start(w, r)
}

// handleGoogleCallback delegates to the OAuth handler: cookie/query state
// binding, one-time consume, code exchange, ID-token verification, and
// account create/link with a session redirect to /.
func (d *appDeps) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	if d.oauth == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	d.oauth.Callback(w, r)
}
