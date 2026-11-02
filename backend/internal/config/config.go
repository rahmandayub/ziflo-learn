package config

import (
	"log"
	"os"
	"strconv"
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
	//   "nonblocking" - same tool, declared NON_BLOCKING with SILENT
	//                   scheduling, plus a speak-first system instruction, so
	//                   Kai speaks his reply before the correction is produced.
	//                   Opt-in only: the failed WHEN_IDLE and instruction-less
	//                   variants were removed (see the correction-path spec).
	// Empty defaults to blocking, so nothing changes unless explicitly opted in.
	CorrectionMode string
	// FeedbackProfile selects the feedback contract:
	//   ""   - v1, correction only (shipped default)
	//   "v2" - two layers: correction + naturalness/register alternatives
	// Opt-in only, for the same reason as CorrectionMode: a typo must never
	// silently change what learners see.
	FeedbackProfile string
	// EnhancementTrigger decides when the v2 enhancement pass runs. It only
	// has meaning when FeedbackProfile is v2:
	//   "mismatch" (default) - only on turns the correction layer left clean,
	//                          which is where the learner would otherwise get
	//                          nothing at all.
	//   "always"             - every turn. Costs a second call per turn.
	//   "off"                - v2 correction contract without layer 2.
	EnhancementTrigger string
	// FeedbackRollout is the percentage of sessions (0-100) that get v2 when
	// FeedbackProfile is unset. 0 means v2 is only reachable by setting
	// ZIFLO_FEEDBACK_PROFILE explicitly, which is the shipped default.
	FeedbackRollout int
	// FeedbackKillSwitch disables v2 for every session regardless of profile
	// or rollout. Checked at session start, so flipping it takes effect on the
	// next call without a deploy.
	FeedbackKillSwitch bool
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
		MaxTextLen:         500,
		MaxAudioBytes:      65536,
		MaxSessionMins:     30,
		Debug:              isDebugEnabled(),
		CorrectionMode:     correctionMode(),
		FeedbackProfile:    feedbackProfileEnv(),
		EnhancementTrigger: enhancementTriggerEnv(),
		FeedbackRollout:    feedbackRolloutEnv(),
		FeedbackKillSwitch: feedbackKillSwitchEnv(),
	}
}

// Enhancement triggers. See Config.EnhancementTrigger.
const (
	EnhancementTriggerMismatch = "mismatch"
	EnhancementTriggerAlways   = "always"
	EnhancementTriggerOff      = "off"
)

// enhancementTriggerEnv reads ZIFLO_ENHANCEMENT_TRIGGER. Unknown values fall
// back to the cheapest safe policy rather than to "always", so a typo cannot
// silently double the per-turn cost.
func enhancementTriggerEnv() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_ENHANCEMENT_TRIGGER"))) {
	case EnhancementTriggerAlways:
		return EnhancementTriggerAlways
	case EnhancementTriggerOff:
		return EnhancementTriggerOff
	default:
		return EnhancementTriggerMismatch
	}
}

// feedbackRolloutEnv reads ZIFLO_FEEDBACK_ROLLOUT as a percentage. Anything
// outside 0-100, or unparseable, means 0: no traffic moves to v2 by accident.
func feedbackRolloutEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_FEEDBACK_ROLLOUT"))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 100 {
		log.Printf("[CONFIG] ZIFLO_FEEDBACK_ROLLOUT=%q is not 0-100; treating as 0 (v2 off)", v)
		return 0
	}
	return n
}

// feedbackKillSwitchEnv reads ZIFLO_FEEDBACK_KILL. Truthy means v2 is off for
// every session. This is the emergency lever: it overrides both the explicit
// profile and the rollout percentage.
func feedbackKillSwitchEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_FEEDBACK_KILL"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// Feedback profiles. See Config.FeedbackProfile.
const FeedbackProfileV2 = "v2"

// feedbackProfileEnv reads ZIFLO_FEEDBACK_PROFILE. Empty or unknown means v1,
// so the shipped behaviour cannot change by accident.
func feedbackProfileEnv() string {
	if strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_FEEDBACK_PROFILE"))) == FeedbackProfileV2 {
		return FeedbackProfileV2
	}
	return ""
}

// Correction modes. See Config.CorrectionMode.
const (
	CorrectionModeBlocking    = "blocking"
	CorrectionModeNonBlocking = "nonblocking"
)

// correctionMode reads ZIFLO_CORRECTION_MODE. Unknown or empty means blocking,
// so a typo can never silently switch the product to an unmeasured path.
func correctionMode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_CORRECTION_MODE"))) {
	case CorrectionModeNonBlocking:
		return CorrectionModeNonBlocking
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
