package main

import (
	"context"
	"encoding/json"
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
	"ziflo/backend/internal/session"
	"ziflo/backend/migrations"
)

// newHandler builds the route table. Extracted from main so the admission
// guards (origin, token, caps, frame size) can be tested with httptest.
// store is nil in unit tests that never touch auth; production startup
// always opens the DB first (main refuses to continue without it once the
// Task 13 fail-closed checks land — until then a missing URL only warns).
func newHandler(cfg *config.Config, metrics *obs.ZifloMetrics, store *auth.Store) http.Handler {
	adm := newAdmission(cfg)
	// An unparsable trusted-proxy CIDR must halt startup fail-closed; that
	// refusal belongs to Task 13. Until it lands, log loudly and ignore
	// X-Forwarded-For (direct-peer mode) rather than failing open.
	trusted, err := cfg.TrustedProxies()
	if err != nil {
		log.Printf("[SERVER] invalid ZIFLO_TRUSTED_PROXY_CIDR: %v; ignoring X-Forwarded-For until configured", err)
		trusted = nil
	}
	deps := &appDeps{
		cfg:     cfg,
		store:   store,
		metrics: metrics,
		limiter: auth.NewLimiter(cfg.RegisterPerIPPerHour),
		sem:     auth.NewSemaphore(auth.Argon2MaxConcurrent),
		trusted: trusted,
		live:    NewLiveRegistry(),
		breaker: NewGlobalBreaker(cfg.DailyCallsGlobal),
	}
	// Google OAuth shares the store, the per-IP limiter bucket family, and
	// the trusted-proxy nets. Its state store is per-process (in-memory,
	// design §7); provider calls stay lazy so handler construction never
	// touches the network.
	deps.oauth = auth.NewOAuth(store, auth.NewStateStore(),
		cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURL, cfg.CookieSecure)
	deps.oauth.Limiter = deps.limiter
	deps.oauth.Trusted = deps.trusted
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
	// Readiness fails without key/model so orchestrators stop routing to broken instances.
	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if cfg.GeminiAPIKey == "" || cfg.GeminiModel == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "not-ready"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
	})

	mux.HandleFunc("/ws/live", func(w http.ResponseWriter, r *http.Request) {
		// Admission owns origin, token, concurrency caps, frame size and the
		// idle deadline. A rejection has already written the HTTP response.
		conn, release, ok := adm.admit(w, r)
		if !ok {
			return
		}

		lang := r.URL.Query().Get("lang")
		level := r.URL.Query().Get("level")
		voice := r.URL.Query().Get("voice")
		persona := r.URL.Query().Get("persona")
		topic := r.URL.Query().Get("topic")
		// Per-user "Style suggestions" toggle (Phase 4, default OFF).
		// ?style=1|true|on enables the v2 enhancement pass for this session.
		style := r.URL.Query().Get("style")
		// Query values are attacker-controlled: sanitize before they reach a
		// plain-text log line (a newline would forge a second record).
		log.Printf("[SERVER] New client connected: %s (lang: %s, level: %s, voice: %s, persona: %s, topic_set: %v)",
			conn.RemoteAddr().String(),
			obs.SanitizeField(lang, 40), obs.SanitizeField(level, 32),
			obs.SanitizeField(voice, 32), obs.SanitizeField(persona, 32), topic != "")
		sess := session.NewSession(conn, cfg, lang, level, voice, persona, topic)
		switch style {
		case "1", "true", "yes", "on":
			sess.SetStyleSuggestions(true)
		}
		sess.SetMetrics(metrics)
		// Session.Start carries its own panic boundary, so a bad turn closes
		// that call only (ERR-7). release returns the concurrency slot.
		go func() {
			defer release()
			sess.Start()
		}()
	})

	deps.routes(mux)

	return withSecurityHeaders(mux)
}

func main() {
	cfg := config.LoadConfig()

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

	// Auth session store. Until the Task 13 fail-closed checks land, a
	// missing URL only warns and leaves a nil store (unit tests that never
	// touch auth keep passing); every auth handler already refuses with
	// 503 when the store is nil.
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
