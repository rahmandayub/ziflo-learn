package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/mail"
	"ziflo/backend/internal/obs"
)

// Shared HTTP foundation for the JSON API routes (auth first, /me/* later).
// Error shape is always {"code": "...", "message": "..."}; admission.go's
// plaintext http.Error rejections stay on the pre-auth transport path only.

// appDeps carries the handler dependencies. store is nil only in unit tests
// that never touch auth; production startup always sets it (config.Validate
// refuses to start without a DB URL). limiter, sem
// and trusted are always set by newHandler; the nil guards in the handlers
// only protect hypothetical direct appDeps constructions in tests. oauth is
// always set by newHandler (sharing the limiter and trusted nets); its own
// nil guard answers 503.
type appDeps struct {
	cfg     *config.Config
	store   *auth.Store
	metrics *obs.ZifloMetrics
	limiter *auth.Limiter
	sem     auth.Semaphore
	trusted []*net.IPNet
	oauth   *auth.OAuth
	// live is the one-active-call-per-user registry (design §7). One per
	// process, created by newHandler; the /me/usage handler reads it for
	// callActive and Task 11 reserves/releases around the Gemini dial.
	live *LiveRegistry
	// resumeStore holds short-lived per-user Gemini resumption handles
	// scoped by settings fingerprint for seamless WS auto-reconnects (?resume=1).
	resumeStore *ResumeStore
	// breaker is the optional process-wide daily circuit breaker
	// (ZIFLO_DAILY_CALLS_GLOBAL, 0 = off). admitCall checks it before
	// every ChargeCall; Task 11 maps its rejection to quota_exceeded.
	breaker *GlobalBreaker
	// adm owns the WS upgrade path (session, origin, token, caps). Kept on
	// the deps so handleWSLive (ws_gate.go) and tests share one admission.
	adm *admission
	// geminiLimiter is the one process-wide token budget. It is built from
	// config so ZIFLO_TPM_* values apply, and injected into every session so
	// two calls on the same key share one bucket (BYOK: one bucket per user).
	geminiLimiter *gemini.PerKeyLimiter
	// secretBox seals and opens per-user API keys at rest. Nil when no KEK is
	// configured (dev without BYOK): the key routes then answer 503 and the WS
	// gate falls back to the platform key, if one exists.
	secretBox *auth.SecretBox
	// mailer sends the email-verification link; nil means verification is off
	// (no SMTP configured) and accounts simply stay unverified. Handlers must
	// treat nil as "feature unavailable", never as an error to log per request.
	mailer mail.Sender
	voices *gemini.VoicesClient
	// dialServe runs the provider leg for one admitted call and blocks until
	// the call ends; a returned error means the call never connected (refund
	// path). Nil selects defaultDialServe (sess.Start, whose non-nil return
	// is exactly the initial-dial failure). Tests stub this to avoid
	// dialing Gemini.
	dialServe func(ctx context.Context, call *wsCall) error
	// wsHeartbeatInterval overrides the per-minute usage charge tick
	// (production default one minute). Tests use a short interval to drive
	// the fail-closed path without waiting a minute per tick.
	wsHeartbeatInterval time.Duration
	// hbCharge overrides the per-tick usage write (production: the store's
	// HeartbeatMinute on the pinned day). Tests inject failures to prove the
	// loop closes the call fail-closed after three write errors.
	hbCharge func(ctx context.Context, userID uuid.UUID, day time.Time, maxMinutes int) (bool, error)
}

// routes registers the session-auth endpoints. Called from newHandler after
// the pre-existing routes so the auth surface grows in one place.
func (d *appDeps) routes(mux *http.ServeMux) {
	mux.Handle("POST /auth/register", csrfGuard(http.HandlerFunc(d.handleRegister)))
	mux.Handle("POST /auth/login", csrfGuard(http.HandlerFunc(d.handleLogin)))
	mux.Handle("POST /auth/logout", csrfGuard(d.requireSession(d.handleLogout)))
	// Account recovery. forgot answers 202 for every address (no enumeration)
	// and mails a 1-hour, single-use link; reset spends that link and revokes
	// every session; change is the signed-in path and needs the old password.
	mux.Handle("POST /auth/password/forgot", csrfGuard(http.HandlerFunc(d.handleForgotPassword)))
	mux.Handle("POST /auth/password/reset", csrfGuard(http.HandlerFunc(d.handleResetPassword)))
	mux.Handle("POST /auth/password/change", csrfGuard(d.requireSession(d.handleChangePassword)))
	// The verification link is opened from a mail client, so it is a plain GET
	// with no CSRF guard: the token is the capability, and there is no session
	// to ride on. Resending needs a session because it spends a mail budget.
	mux.Handle("GET /auth/verify-email", http.HandlerFunc(d.handleVerifyEmail))
	mux.Handle("POST /auth/verify-email/resend", csrfGuard(d.requireSession(d.handleResendVerification)))
	mux.Handle("GET /auth/me", d.requireSession(d.handleMe))
	mux.Handle("GET /me/preferences", d.requireSession(d.handleGetPreferences))
	mux.Handle("PUT /me/preferences", csrfGuard(d.requireSession(d.handlePutPreferences)))
	mux.Handle("GET /api/catalog", http.HandlerFunc(d.handleGetCatalog))
	mux.Handle("GET /me/voices", d.requireSession(d.handleGetVoices))
	mux.Handle("GET /me/usage", d.requireSession(d.handleGetUsage))
	mux.Handle("GET /me/corrections", d.requireSession(d.handleListCorrections))
	mux.Handle("PUT /me/corrections", csrfGuard(d.requireSession(d.handlePutCorrections)))
	mux.Handle("POST /me/corrections", csrfGuard(d.requireSession(d.handlePostCorrection)))
	mux.Handle("DELETE /me/corrections/{id}", csrfGuard(d.requireSession(d.handleDeleteCorrection)))
	mux.Handle("DELETE /me/account", csrfGuard(d.requireSession(d.handleDeleteAccount)))
	// BYOK: the user's own Gemini key. Write routes need the CSRF header like
	// every other mutation; GET only reports presence and last4.
	mux.Handle("GET /me/api-key", d.requireSession(d.handleGetAPIKey))
	mux.Handle("PUT /me/api-key", csrfGuard(d.requireSession(d.handlePutAPIKey)))
	mux.Handle("DELETE /me/api-key", csrfGuard(d.requireSession(d.handleDeleteAPIKey)))
	// Google OAuth start/callback are top-level GET navigations (no
	// X-Requested-With header possible); the cookie/query state binding is
	// the CSRF control, so no csrfGuard here.
	mux.Handle("GET /auth/google/start", http.HandlerFunc(d.handleGoogleStart))
	mux.Handle("GET /auth/google/callback", http.HandlerFunc(d.handleGoogleCallback))
}

// httpError writes the JSON error shape. code is the machine-readable token
// (auth_required, validation_failed, ...) and message is human-readable.
func httpError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

// rateLimited writes the 429 JSON error for exhausted auth rate-limit
// buckets and a full argon2 semaphore. Same {"code","message"} shape as
// every other API error; the copy stays generic on purpose.
func rateLimited(w http.ResponseWriter) {
	httpError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
}

// decodeJSON reads at most bodyCapBytes+1 bytes and unmarshals into dst.
// Oversize bodies, unreadable bodies, and malformed JSON all fail closed
// with 400 validation_failed and return false; callers return immediately.
func decodeJSON(w http.ResponseWriter, r *http.Request, bodyCapBytes int, dst any) bool {
	if r.Body == nil {
		httpError(w, http.StatusBadRequest, "validation_failed", "empty body")
		return false
	}
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, int64(bodyCapBytes)+1))
	if err != nil {
		httpError(w, http.StatusBadRequest, "validation_failed", "unreadable body")
		return false
	}
	if len(data) > bodyCapBytes {
		httpError(w, http.StatusBadRequest, "validation_failed", "body too large")
		return false
	}
	if err := json.Unmarshal(data, dst); err != nil {
		httpError(w, http.StatusBadRequest, "validation_failed", "invalid JSON")
		return false
	}
	return true
}

// csrfGuard requires the X-Requested-With: Ziflo header on mutating routes.
// SameSite=Lax cookies already block cross-site POSTs; this is defense in
// depth (and the only CSRF control for non-cookie-observant clients).
// Browsers cannot set this header cross-origin without a CORS preflight,
// which this server never grants.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Requested-With") != "Ziflo" {
			httpError(w, http.StatusForbidden, "forbidden", "missing or invalid X-Requested-With header")
			return
		}
		next.ServeHTTP(w, r)
	})
}
