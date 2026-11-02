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

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/obs"
	"ziflo/backend/internal/session"
)

func makeUpgrader(cfg *config.Config) websocket.Upgrader {
	allowed := make(map[string]struct{}, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		allowed[o] = struct{}{}
	}
	return websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			// Non-browser clients send no Origin; allow them (curl, native WS).
			if origin == "" {
				return true
			}
			_, ok := allowed[origin]
			if !ok {
				log.Printf("[SERVER] Rejected WS origin: %s", origin)
			}
			return ok
		},
	}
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

	upgrader := makeUpgrader(cfg)
	// One registry per process; the scrape endpoint reads it (OBS-4).
	metrics := obs.NewZifloMetrics(obs.NewRegistry())
	mux := http.NewServeMux()

	// Prometheus scrape. Not authenticated: mount behind a network policy.
	mux.Handle("/metrics", obs.Handler(metrics.Registry()))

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
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Printf("[SERVER] Upgrade to WebSocket failed: %v", err)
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
		// Topic is free-form user text; log whether one was set, not its content.
		log.Printf("[SERVER] New client connected: %s (lang: %s, level: %s, voice: %s, persona: %s, topic_set: %v)", conn.RemoteAddr().String(), lang, level, voice, persona, topic != "")
		sess := session.NewSession(conn, cfg, lang, level, voice, persona, topic)
		switch style {
		case "1", "true", "yes", "on":
			sess.SetStyleSuggestions(true)
		}
		sess.SetMetrics(metrics)
		// Run session in background goroutine. Session.Start carries its own
		// panic boundary, so a bad turn closes that call only (ERR-7).
		go sess.Start()
	})

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%s", cfg.Port),
		Handler:           mux,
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
