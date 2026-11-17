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

	"ziflo/backend/internal/auth"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/db"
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
	deps := &appDeps{
		cfg:     cfg,
		store:   store,
		metrics: metrics,
		limiter: auth.NewLimiter(cfg.RegisterPerIPPerHour),
		sem:     auth.NewSemaphore(auth.Argon2MaxConcurrent),
		trusted: trusted,
		live:    NewLiveRegistry(),
		breaker: NewGlobalBreaker(cfg.DailyCallsGlobal),
		adm:     adm,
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
		deps.oauth.OnSessionsRevoked = deps.live.CloseByUser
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

// readinessHandler keeps /ready DB-aware while /health stays DB-free. A key or
// model gap and a DB gap both report 503 with a machine-readable reason so an
// orchestrator holds traffic instead of proxying to a broken instance.
func readinessHandler(cfg *config.Config, dbPing func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		notReady := func(reason string) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "not-ready", "reason": reason})
		}
		if cfg.GeminiAPIKey == "" || cfg.GeminiModel == "" {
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
	// Readiness fails without key/model or a reachable DB so orchestrators
	// stop routing to broken instances. /health above stays DB-free.
	mux.HandleFunc("/ready", readinessHandler(cfg, readinessPing(cfg, store)))

	// /ws/live owns the mandatory-session gate and the per-user cost
	// controls (design §7/§8); see handleWSLive in ws_gate.go. The gate runs
	// synchronously in the handler goroutine: heartbeat and warning ride
	// alongside the blocking provider leg inside, and the slot releases when
	// the handler returns, so no extra goroutine is needed here.
	mux.HandleFunc("/ws/live", deps.handleWSLive)

	deps.routes(mux)

	return withSecurityHeaders(mux)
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
	if cfg.GeminiAPIKey == "" {
		// Deploy safety: do not crash-loop. Stay up so /health succeeds and
		// /ready returns 503 until the key is provided; orchestrator holds traffic.
		log.Println("[SERVER] WARNING: GEMINI_API_KEY is missing — /ready will report not-ready until it is set")
	}

	log.Println("==================================================")
	log.Println("  Ziflo - Live Language Tutor Server (Go)       ")
	log.Println("==================================================")
	log.Printf("Port        : %s\n", cfg.Port)
	log.Printf("Model       : %s\n", cfg.GeminiModel)
	log.Printf("Voice       : %s\n", cfg.VoiceName)
	log.Println("Gemini Key  : Configured (masked)")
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

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%s", cfg.Port),
		Handler:           newHandler(cfg, metrics, store),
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
