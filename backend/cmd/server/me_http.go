package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"ziflo/backend/internal/auth"
)

// Preferences HTTP handlers: GET/PUT /me/preferences (design §7).
// Body cap: 8 KiB for PUT.

// prefsBodyCapBytes bounds preference upsert bodies (design §7).
const prefsBodyCapBytes = 8 * 1024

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
		Voice:            prefs.Voice,
		Persona:          prefs.Persona,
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
	prefs := auth.Preferences{
		TargetLanguage:   req.TargetLanguage,
		Level:            req.Level,
		Voice:            req.Voice,
		Persona:          req.Persona,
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
		Voice:            stored.Voice,
		Persona:          stored.Persona,
		StyleSuggestions: stored.StyleSuggestions,
	})
}
