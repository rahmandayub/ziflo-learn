package config

import (
	"log"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port           string
	GeminiAPIKey   string
	GeminiModel    string
	VoiceName      string
	AllowedOrigins []string
	MaxTextLen     int
	MaxAudioBytes  int
	MaxSessionMins int
	// Debug enables verbose manual-VAD diagnostics for live acceptance runs.
	// Off by default; never logs audio content or user text.
	Debug bool
	// CorrectionMode selects how grammar feedback is produced:
	//   "blocking"    - tool call blocks Kai's speech (the original behaviour)
	//   "nonblocking" - same tool, declared NON_BLOCKING + SILENT scheduling, so
	//                   Kai speaks while the correction is produced
	//   "sidecar"     - no tool at all; a separate text model analyses the final
	//                   transcript in parallel with the live session
	// Empty defaults to blocking, so nothing changes unless explicitly opted in.
	CorrectionMode string
}

func LoadConfig() *Config {
	// Try loading .env file, ignore error if it does not exist (e.g. env vars set in environment)
	if err := godotenv.Load(); err != nil {
		log.Println("[CONFIG] No .env file found or failed to load, reading system environment")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	geminiModel := os.Getenv("GEMINI_MODEL")
	if geminiModel == "" {
		geminiModel = "gemini-3.8-live"
	}

	// Normalize model prefix if user provided "gemini-3.8-live"
	if !strings.HasPrefix(geminiModel, "models/") {
		geminiModel = "models/" + geminiModel
	}

	voiceName := os.Getenv("VOICE_NAME")
	if voiceName == "" {
		voiceName = "Aoede"
	}

	allowedOrigins := []string{"http://localhost:3000", "http://127.0.0.1:3000"}
	usingDefaultOrigins := true
	if v := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); v != "" {
		parts := strings.Split(v, ",")
		allowedOrigins = allowedOrigins[:0]
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				allowedOrigins = append(allowedOrigins, p)
			}
		}
		usingDefaultOrigins = len(allowedOrigins) > 0
	}
	if usingDefaultOrigins {
		// Deploy safety: localhost-only defaults reject every prod browser Origin.
		// Fail-open for local dev, but warn loudly so copy-paste deploys set ALLOWED_ORIGINS.
		log.Println("[CONFIG] WARNING: using default localhost ALLOWED_ORIGINS. Set ALLOWED_ORIGINS to your deployed frontend origin in prod (e.g. https://app.example.com).")
	}

	return &Config{
		Port:           port,
		GeminiAPIKey:   os.Getenv("GEMINI_API_KEY"),
		GeminiModel:    geminiModel,
		VoiceName:      voiceName,
		AllowedOrigins: allowedOrigins,
		// Guardrails for unauthenticated LAN/dev proxy: prevent quota burn.
		MaxTextLen:     500,
		MaxAudioBytes:  65536,
		MaxSessionMins: 30,
		Debug:          isDebugEnabled(),
		CorrectionMode: correctionMode(),
	}
}

// Correction modes. See Config.CorrectionMode.
const (
	CorrectionModeBlocking    = "blocking"
	CorrectionModeNonBlocking = "nonblocking"
	CorrectionModeSidecar     = "sidecar"
)

// correctionMode reads ZIFLO_CORRECTION_MODE. Unknown or empty means blocking,
// so a typo can never silently switch the product to an unmeasured path.
func correctionMode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_CORRECTION_MODE"))) {
	case CorrectionModeNonBlocking:
		return CorrectionModeNonBlocking
	case CorrectionModeSidecar:
		return CorrectionModeSidecar
	default:
		return CorrectionModeBlocking
	}
}

// isDebugEnabled reports whether verbose manual-VAD diagnostics are on.
// Opt-in only: anything other than an explicit truthy value stays quiet.
func isDebugEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_DEBUG"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
