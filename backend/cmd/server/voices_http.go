package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/catalog"
	"ziflo/backend/internal/gemini"
)

// handleGetCatalog returns the curated language, accent, and character catalog.
// Available without needing a Gemini API key so onboarding works immediately.
func (d *appDeps) handleGetCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(catalog.PublicCatalog())
}

// handleGetVoices proxies GET /v1beta/voices?type=prebuilt using the caller's BYOK key
// (or the dev platform key when ZIFLO_ENV=dev).
func (d *appDeps) handleGetVoices(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if d.store == nil {
		httpError(w, http.StatusServiceUnavailable, "unavailable", "store unavailable")
		return
	}
	if d.limiter != nil && !d.limiter.AllowUser(sess.UserID) {
		rateLimited(w)
		return
	}

	apiKey := ""
	row, err := d.store.GetUserAPIKey(r.Context(), sess.UserID)
	switch {
	case err == nil:
		if d.secretBox == nil || row.KeyVersion != d.secretBox.Version() {
			httpError(w, http.StatusUnprocessableEntity, "key_unreadable", "stored key cannot be decrypted")
			return
		}
		plain, decErr := d.secretBox.Open(row.Nonce, row.Ciphertext, []byte(sess.UserID.String()))
		if decErr != nil {
			httpError(w, http.StatusUnprocessableEntity, "key_unreadable", "stored key cannot be decrypted")
			return
		}
		apiKey = string(plain)
	case errors.Is(err, auth.ErrNotFound):
		if d.cfg != nil && d.cfg.Env == "dev" && d.cfg.GeminiAPIKey != "" {
			apiKey = d.cfg.GeminiAPIKey
		} else {
			httpError(w, http.StatusUnprocessableEntity, "key_required", "add your Gemini API key in Settings to browse all voices")
			return
		}
	default:
		httpError(w, http.StatusInternalServerError, "internal", "failed to resolve api key")
		return
	}

	pageSize := 50
	if rawSize := r.URL.Query().Get("page_size"); rawSize != "" {
		if n, convErr := strconv.Atoi(rawSize); convErr == nil && n > 0 && n <= 200 {
			pageSize = n
		}
	}

	if d.voices == nil {
		d.voices = gemini.NewVoicesClient()
	}

	res, err := d.voices.ListPrebuilt(r.Context(), apiKey, gemini.VoicesFilter{
		LanguageCode: r.URL.Query().Get("language_code"),
		Accent:       r.URL.Query().Get("accent"),
		Gender:       r.URL.Query().Get("gender"),
		Search:       r.URL.Query().Get("search"),
		PageSize:     pageSize,
		PageToken:    r.URL.Query().Get("page_token"),
	})
	if err != nil {
		switch gemini.ClassifyProviderError(err) {
		case gemini.ProviderErrorInvalidKey:
			httpError(w, http.StatusUnprocessableEntity, "upstream_invalid_key", "Gemini API key was rejected")
		case gemini.ProviderErrorRateLimited:
			httpError(w, http.StatusTooManyRequests, "upstream_rate_limited", "Gemini Voices API rate limited")
		default:
			httpError(w, http.StatusBadGateway, "upstream_unavailable", "failed to fetch voices from Gemini")
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}
