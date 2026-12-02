package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/db"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/mail"
	"ziflo/backend/internal/obs"
	"ziflo/backend/migrations"
)

// errMissingDatabase is the readiness reason for an unset ZIFLO_DATABASE_URL.
// Startup itself already refuses this outside dev; in dev it is a legitimate
// config, so readiness reports it as a reason instead of dying.
var errMissingDatabase = errors.New("database_url_missing")

// newHandler builds the route table. Extracted from main so the admission
// guards (origin, token, caps, frame size) can be tested with httptest.
// store is nil in unit tests that never touch auth; production startup
// always opens the DB first (config.Validate refuses to start without it).
// newAppDeps builds the shared handler dependencies. Extracted from
// newHandler so tests can assert the wiring (notably the OAuth link hook)
// without serving HTTP.
func newAppDeps(cfg *config.Config, metrics *obs.ZifloMetrics, store *auth.Store) *appDeps {
	adm := newAdmission(cfg, store)
	// An unparsable trusted-proxy CIDR already halted startup in
	// config.Validate; trustedNets fails closed for hand-built test configs.
	trusted := trustedNets(cfg)
	tpmCeiling, safetyPct, minSpacingMs, v2BudgetPct, v2MaxConcurrent := cfg.LimiterConfig()
	deps := &appDeps{
		cfg:         cfg,
		store:       store,
		metrics:     metrics,
		limiter:     auth.NewLimiter(cfg.RegisterPerIPPerHour),
		sem:         auth.NewSemaphore(auth.Argon2MaxConcurrent),
		trusted:     trusted,
		live:        NewLiveRegistry(),
		resumeStore: NewResumeStore(DefaultResumeTTL),
		breaker:     NewGlobalBreaker(cfg.DailyCallsGlobal),
		adm:         adm,
		// One limiter built from config: before this, the process instance was
		// NewPerKeyLimiter(RateLimitConfig{}), so ZIFLO_TPM_* was ignored.
		geminiLimiter: gemini.NewPerKeyLimiter(gemini.RateLimitConfig{
			TPMCeiling:       tpmCeiling,
			SafetyPct:        safetyPct,
			MinTurnSpacingMs: minSpacingMs,
			V2BudgetPct:      v2BudgetPct,
			V2MaxConcurrent:  v2MaxConcurrent,
		}),
	}
	// Email verification: a mailer exists only when SMTP is fully configured.
	// Construction is side-effect free (no dial), so building deps never blocks
	// startup on the mail host.
	if cfg.MailerConfigured() {
		sender, err := mail.NewSMTP(mail.SMTPConfig{
			Addr:        cfg.SMTPAddr,
			Username:    cfg.SMTPUsername,
			Password:    cfg.SMTPPassword,
			From:        cfg.SMTPFrom,
			ImplicitTLS: cfg.SMTPImplicitTLS,
		})
		if err != nil {
			log.Printf("[MAIL] verification disabled, unusable SMTP config: %v", err)
		} else {
			deps.mailer = sender
			log.Printf("[MAIL] verification email enabled via %s", obs.SanitizeField(cfg.SMTPAddr, 80))
		}
	}

	// A malformed KEK already failed config.Validate; a nil box here (dev with
	// no KEK) leaves the BYOK routes answering 503.
	if box, err := auth.NewSecretBox(cfg.KeyEncryptionKey); err == nil {
		deps.secretBox = box
	}
	// Google OAuth shares the store, the per-IP limiter bucket family, and
	// the trusted-proxy nets. Its state store is per-process (in-memory,
	// design §7); provider calls stay lazy so handler construction never
	// touches the network.
	deps.oauth = auth.NewOAuth(store, auth.NewStateStore(),
		cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL, cfg.CookieSecure)
	deps.oauth.Limiter = deps.limiter
	deps.oauth.Trusted = deps.trusted
	// Account linking revokes every session row and closes every live WS of
	// that user (design §8): the OAuth hook is the seam, wired after the
	// OAuth client exists.
	if deps.live != nil && deps.oauth != nil {
		deps.oauth.OnSessionsRevoked = func(userID uuid.UUID) {
			if deps.resumeStore != nil {
				deps.resumeStore.Delete(userID)
			}
			deps.live.CloseByUser(userID)
		}
	}
	return deps
}

// readinessPing resolves the DB probe used by /ready. With no URL the reason
// is emitted instead; a nil store with a URL is a handler-only unit test,
// where there is no live pool to probe.
func readinessPing(cfg *config.Config, store *auth.Store) func(context.Context) error {
	switch {
	case cfg.DatabaseURL == "":
		return func(context.Context) error { return errMissingDatabase }
	case store != nil:
		return store.Ping
	default:
		return func(context.Context) error { return nil }
	}
}

// readinessHandler keeps /ready DB-aware while /health stays DB-free. A model
// gap, a missing KEK, or a DB gap reports 503 with a machine-readable reason so
// an orchestrator holds traffic instead of proxying to a broken instance.
//
// Pure BYOK: the platform Gemini key is NOT a readiness input. A deployed
// instance without one is healthy as long as users can bring their own, and
// config.Validate refuses to start with one outside dev anyway.
func readinessHandler(cfg *config.Config, dbPing func(context.Context) error) http.HandlerFunc {
	return readinessHandlerWithDrain(cfg, dbPing, nil)
}

func readinessHandlerWithDrain(cfg *config.Config, dbPing func(context.Context) error, isDraining func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		notReady := func(reason string) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "not-ready", "reason": reason})
		}
		if isDraining != nil && isDraining() {
			notReady("draining")
			return
		}
		if cfg.GeminiModel == "" {
			notReady("not_ready")
			return
		}
		// Without a KEK no stored user key can be opened, so every call would
		// fail at the gate: hold traffic instead of accepting sessions.
		if cfg.Env != "dev" && cfg.KeyEncryptionKey == "" {
			notReady("missing_key_encryption_key")
			return
		}
		// Dev keeps the platform-key convenience path; a dev server with
		// neither a platform key nor a KEK has no way to dial at all.
		if cfg.Env == "dev" && cfg.GeminiAPIKey == "" && cfg.KeyEncryptionKey == "" {
			notReady("not_ready")
			return
		}
		if err := dbPing(r.Context()); err != nil {
			if errors.Is(err, errMissingDatabase) {
				notReady("missing_database")
			} else {
				notReady("database_unavailable")
			}
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
	}
}

func newHandler(cfg *config.Config, metrics *obs.ZifloMetrics, store *auth.Store) http.Handler {
	h, _ := newHandlerWithDeps(cfg, metrics, store)
	return h
}

func newHandlerWithDeps(cfg *config.Config, metrics *obs.ZifloMetrics, store *auth.Store) (http.Handler, *appDeps) {
	deps := newAppDeps(cfg, metrics, store)
	mux := http.NewServeMux()

	// Prometheus scrape. Behind an optional bearer token; still best mounted
	// behind a network policy (it exposes operational counters only).
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		if !bearerTokenOK(r, cfg.MetricsToken) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		obs.Handler(metrics.Registry()).ServeHTTP(w, r)
	})

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status": "healthy",
			"app":    "ziflo-backend",
		})
	})
	// Readiness fails without key/model, a reachable DB, or while draining so
	// orchestrators stop routing to broken or shutting-down instances.
	mux.HandleFunc("/ready", readinessHandlerWithDrain(cfg, readinessPing(cfg, store), deps.live.IsDraining))

	// /ws/live owns the mandatory-session gate and the per-user cost
	// controls (design §7/§8); see handleWSLive in ws_gate.go. The gate runs
	// synchronously in the handler goroutine: heartbeat and warning ride
	// alongside the blocking provider leg inside, and the slot releases when
	// the handler returns, so no extra goroutine is needed here.
	mux.HandleFunc("/ws/live", deps.handleWSLive)

	deps.routes(mux)

	// Single-origin staging: the pre-rendered Nuxt build is served by this
	// same process. Registered last so every API route keeps priority.
	if cfg.StaticDir != "" {
		static, err := staticHandler(cfg.StaticDir)
		if err != nil {
			log.Fatalf("[SERVER] unusable ZIFLO_STATIC_DIR %q: %v", cfg.StaticDir, err)
		}
		mux.Handle("/", static)
	}

	return withSecurityHeaders(mux), deps
}

func main() {
	cfg := config.LoadConfig()

	// Fail closed before binding a port: an unsafe production config must die
	// at startup rather than serving with auth/origin checks silently off.
	if err := cfg.Validate(); err != nil {
		log.Fatalf("[CONFIG] refusing to start: %v", err)
	}

	if _, err := strconv.Atoi(cfg.Port); err != nil {
		log.Fatalf("[SERVER] Invalid PORT %q: must be numeric", cfg.Port)
	}
	// BYOK: no platform key is expected. Say which mode is in effect so a log
	// reader can tell "users bring keys" from "dev fallback key configured".
	if cfg.GeminiAPIKey != "" {
		log.Println("[SERVER] GEMINI_API_KEY is set (dev fallback only; never used outside ZIFLO_ENV=dev)")
	} else {
		log.Println("[SERVER] BYOK mode: calls use each user's stored key")
	}

	logStaticDir(cfg.StaticDir)
	log.Println("==================================================")
	log.Println("  Ziflo - Live Language Tutor Server (Go)       ")
	log.Println("==================================================")
	log.Printf("Port        : %s\n", cfg.Port)
	log.Printf("Model       : %s\n", cfg.GeminiModel)
	log.Printf("Voice       : %s\n", cfg.VoiceName)
	// Never print the value, and never claim a platform key exists when the
	// deployment is pure BYOK (the only mode outside dev).
	if cfg.GeminiAPIKey != "" {
		log.Println("Gemini Key  : dev fallback configured (masked)")
	} else {
		log.Println("Gemini Key  : none (BYOK: each user supplies their own)")
	}
	log.Printf("Origins     : %v\n", cfg.AllowedOrigins)

	// One registry per process; the scrape endpoint reads it (OBS-4).
	metrics := obs.NewZifloMetrics(obs.NewRegistry())

	// Auth session store. Production is guaranteed a URL by cfg.Validate;
	// dev may still run without one (auth handlers then refuse with 503 and
	// /ready reports missing_database).
	var store *auth.Store
	if cfg.DatabaseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		pool, err := db.Open(ctx, cfg.DatabaseURL)
		cancel()
		if err != nil {
			log.Fatalf("[SERVER] database unavailable: %v", err)
		}
		defer pool.Close()
		mctx, mcancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer mcancel()
		if err := db.Migrate(mctx, pool, migrations.FS); err != nil {
			log.Fatalf("[SERVER] database migration failed: %v", err)
		}
		store = auth.NewStore(pool)
	} else {
		log.Println("[SERVER] WARNING: ZIFLO_DATABASE_URL is missing — auth routes are unavailable until it is set")
	}

	handler, deps := newHandlerWithDeps(cfg, metrics, store)
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%s", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Serve in a goroutine but report failure to main: log.Fatalf here would
	// skip deferred cleanup and bypass graceful shutdown (DEBUGGING-STANDARDS ERR-6).
	serveErr := make(chan error, 1)
	go func() {
		log.Printf("[SERVER] Listening on http://localhost:%s\n", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serveErr <- err
		}
	}()

	var exitCode int
	select {
	case err := <-serveErr:
		log.Printf("[SERVER] Server crashed: %v", err)
		exitCode = 1
	case <-ctx.Done():
	}

	// Drain live WebSocket calls before srv.Shutdown because http.Server.Shutdown
	// does not wait for hijacked connections.
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
	deps.live.Drain(drainCtx)
	drainCancel()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[SERVER] Graceful shutdown failed: %v", err)
	}
	log.Println("[SERVER] Shutdown complete")
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
