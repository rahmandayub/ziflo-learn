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
	"ziflo/backend/internal/gemini"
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
	mux := http.NewServeMux()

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

	mux.HandleFunc("/api/suggest-help", func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req gemini.SuggestHelpRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		resp := gemini.FetchHelpSuggestions(r.Context(), cfg.GeminiAPIKey, req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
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
		log.Printf("[SERVER] New client connected: %s (lang: %s, level: %s, voice: %s, persona: %s, topic: %q)", conn.RemoteAddr().String(), lang, level, voice, persona, topic)
		sess := session.NewSession(conn, cfg, lang, level, voice, persona, topic)
		// Run session in background goroutine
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
	go func() {
		log.Printf("[SERVER] Listening on http://localhost:%s\n", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[SERVER] Server crashed: %v", err)
		}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[SERVER] Graceful shutdown failed: %v", err)
	}
	log.Println("[SERVER] Shutdown complete")
}

