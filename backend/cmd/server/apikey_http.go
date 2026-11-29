package main

// Per-user Gemini credentials (BYOK) over HTTP.
//
// Pure BYOK: a call cannot start without a stored key, so this route is part
// of the product, not an optional extra. The key travels browser -> TLS ->
// this handler exactly once, is sealed immediately, and is never read back:
// responses carry only has_key and last4.

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"ziflo/backend/internal/auth"
)

// apiKeyBodyCapBytes bounds the PUT body: a key is <= 200 chars, so 4 KiB is
// generous while still refusing a body used as a memory lever.
const apiKeyBodyCapBytes = 4 << 10

type apiKeyResponse struct {
	HasKey    bool   `json:"has_key"`
	Last4     string `json:"last4,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func newAPIKeyResponse(meta *auth.APIKeyMeta) apiKeyResponse {
	out := apiKeyResponse{HasKey: meta.HasKey}
	if meta.HasKey {
		out.Last4 = meta.Last4
		if !meta.UpdatedAt.IsZero() {
			out.UpdatedAt = meta.UpdatedAt.UTC().Format(time.RFC3339)
		}
	}
	return out
}

// handleGetAPIKey reports whether a key is stored. It never returns the key.
func (d *appDeps) handleGetAPIKey(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	meta, err := d.store.GetUserAPIKeyMeta(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("[AUTH] api key meta: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(newAPIKeyResponse(meta))
}

// handlePutAPIKey validates, seals and stores the caller's key.
//
// A wrong-but-well-formed key is accepted here on purpose: verifying it would
// need a live provider call, and the first real call already returns
// upstream_invalid_key with actionable copy. Accepting it costs the user
// nothing and gives the operator no way to spend their own quota.
func (d *appDeps) handlePutAPIKey(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil || d.secretBox == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "key storage unavailable")
		return
	}
	var req struct {
		APIKey string `json:"api_key"`
	}
	if !decodeJSON(w, r, apiKeyBodyCapBytes, &req) {
		return
	}
	// Trim only surrounding whitespace: a key pasted from a web page often
	// carries a trailing newline, and silently rejecting that would be a bad
	// first-run experience that looks like a wrong key.
	key := strings.TrimSpace(req.APIKey)
	if err := auth.ValidateAPIKeyFormat(key); err != nil {
		httpError(w, http.StatusBadRequest, "invalid_key_format",
			"That does not look like a Gemini API key. Paste the full key from Google AI Studio.")
		return
	}
	aad := []byte(sess.UserID.String())
	nonce, ct, err := d.secretBox.Seal([]byte(key), aad)
	if err != nil {
		log.Printf("[AUTH] api key seal: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	meta, err := d.store.SetUserAPIKey(r.Context(), sess.UserID, d.secretBox.Version(), nonce, ct, auth.Last4Of(key))
	if err != nil {
		log.Printf("[AUTH] api key store: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(newAPIKeyResponse(meta))
}

// handleDeleteAPIKey removes the stored key. Idempotent.
func (d *appDeps) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "auth store unavailable")
		return
	}
	if err := d.store.DeleteUserAPIKey(r.Context(), sess.UserID); err != nil {
		log.Printf("[AUTH] api key delete: %v", err)
		httpError(w, http.StatusInternalServerError, "internal", "request failed")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(apiKeyResponse{HasKey: false})
}
