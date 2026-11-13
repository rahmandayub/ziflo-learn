package config

import (
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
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
	// --- Phase 2: per-key token budgeting (shared-key and BYOK) --------------
	// TPMCeiling is the tokens-per-minute ceiling for one API key. Default
	// 67k is the measured ceiling on the evaluation key; override per key tier
	// (some BYOK tiers are lower). Env ZIFLO_TPM_CEILING.
	TPMCeiling int
	// TPMSafetyPct reserves headroom under the ceiling for in-flight turns
	// and reply variance. Default 15. Env ZIFLO_TPM_SAFETY_PCT.
	TPMSafetyPct int
	// TPMMinSpacingMs enforces a minimum gap between admitted enhancement
	// passes. Default 0 (human cadence already paces turns). Env
	// ZIFLO_TPM_MIN_SPACING_MS.
	TPMMinSpacingMs int
	// V2BudgetPct caps enhancement tokens at this share of the effective
	// budget, so v2 cannot starve conversation replies or v1 corrections.
	// Default 20. Env ZIFLO_V2_BUDGET_PCT.
	V2BudgetPct int
	// V2MaxConcurrent caps in-flight enhancement passes process-wide.
	// Default 2. Env ZIFLO_V2_MAX_CONCURRENT.
	V2MaxConcurrent int
	// EnhancementPool enables per-user-session connection reuse for the
	// enhancement pass (Phase 5). Default off until measured. Env
	// ZIFLO_ENHANCEMENT_POOL=1.
	EnhancementPool bool

	// --- Security / hardening ------------------------------------------------
	// WSReadLimitBytes caps one browser WebSocket frame before it is buffered.
	// Without it gorilla/websocket has no limit and one frame can exhaust
	// memory. Env ZIFLO_WS_READ_LIMIT_BYTES (default 1 MiB).
	WSReadLimitBytes int64
	// WSIdleTimeout closes a browser connection that goes silent, so a dead
	// peer cannot hold a Gemini session open forever. Env
	// ZIFLO_WS_IDLE_TIMEOUT_SECONDS (default 75s).
	WSIdleTimeout time.Duration
	// MaxSessionsPerIP bounds concurrent live sessions from one peer IP.
	// Env ZIFLO_MAX_SESSIONS_PER_IP (default 8).
	MaxSessionsPerIP int
	// MaxTotalSessions bounds concurrent live sessions process-wide.
	// Env ZIFLO_MAX_TOTAL_SESSIONS (default 256).
	MaxTotalSessions int
	// ClientToken, when set, is required to open /ws/live (query "token" or
	// Authorization: Bearer). Empty keeps the historical open-LAN behaviour
	// for local development. Env ZIFLO_CLIENT_TOKEN.
	ClientToken string
	// MetricsToken, when set, is required for /metrics (Authorization:
	// Bearer). Empty keeps the scrape open; mount it behind a network policy.
	// Env ZIFLO_METRICS_TOKEN.
	MetricsToken string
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

	geminiModel, err := gemini.ValidateModel(os.Getenv("GEMINI_MODEL"))
	if err != nil {
		log.Fatalf("invalid GEMINI_MODEL: %v", err)
	}

	voiceName := os.Getenv("VOICE_NAME")
	if voiceName == "" {
		voiceName = "Aoede"
	}

	allowedOrigins := normalizeOrigins([]string{"http://localhost:3000", "http://127.0.0.1:3000"})
	usingDefaultOrigins := true
	if originsValue := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS")); originsValue != "" {
		allowedOrigins = normalizeOrigins(splitOrigins(originsValue))
		usingDefaultOrigins = false
		if len(allowedOrigins) == 0 {
			// Fail closed and say so: a typo must not widen access, and it must
			// not look like a healthy deploy while every browser is rejected.
			log.Printf("[CONFIG] ERROR: ALLOWED_ORIGINS=%q contains no usable origin; every browser WebSocket origin will be rejected",
				obs.SanitizeField(originsValue, 128))
		}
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
		TPMCeiling:         tpmCeilingEnv(),
		TPMSafetyPct:       tpmSafetyPctEnv(),
		TPMMinSpacingMs:    tpmMinSpacingMsEnv(),
		V2BudgetPct:        v2BudgetPctEnv(),
		V2MaxConcurrent:    v2MaxConcurrentEnv(),
		EnhancementPool:    enhancementPoolEnv(),
		WSReadLimitBytes:   wsReadLimitBytesEnv(),
		WSIdleTimeout:      wsIdleTimeoutEnv(),
		MaxSessionsPerIP:   maxSessionsPerIPEnv(),
		MaxTotalSessions:   maxTotalSessionsEnv(),
		ClientToken:        strings.TrimSpace(os.Getenv("ZIFLO_CLIENT_TOKEN")),
		MetricsToken:       strings.TrimSpace(os.Getenv("ZIFLO_METRICS_TOKEN")),
	}
}

// splitOrigins splits a comma-separated origin list.
func splitOrigins(raw string) []string {
	return strings.Split(raw, ",")
}

// normalizeOrigins canonicalises origin patterns so a trailing slash, mixed
// case or a blank CSV field cannot silently reject every browser request.
// Entries that are not http(s) origins are dropped. Duplicates are removed in
// input order.
func normalizeOrigins(entries []string) []string {
	out := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, raw := range entries {
		canonical, ok := normalizeOrigin(raw)
		if !ok {
			continue
		}
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	return out
}

// normalizeOrigin returns scheme://host[:port], lower-cased and without a
// trailing slash, for http(s) origins only. Wildcard hosts ("*.example.com")
// are preserved as patterns and are only meaningful for OriginAllowed.
func normalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(u.Host)
	if host == "" {
		return "", false
	}
	return scheme + "://" + host, true
}

// OriginAllowed reports whether one browser Origin matches the configured
// patterns. An empty or opaque Origin ("null") is never allowed: absence of a
// header is handled by the caller, not treated as an allowed origin.
func OriginAllowed(patterns []string, origin string) bool {
	canonical, ok := normalizeOrigin(origin)
	if !ok {
		return false
	}
	o, err := url.Parse(canonical)
	if err != nil {
		return false
	}
	for _, pattern := range patterns {
		normalizedPattern, ok := normalizeOrigin(pattern)
		if !ok {
			continue
		}
		if normalizedPattern == canonical {
			return true
		}
		p, err := url.Parse(normalizedPattern)
		if err != nil {
			continue
		}
		if !strings.HasPrefix(p.Host, "*.") || p.Scheme != o.Scheme {
			continue
		}
		suffix := p.Host[1:] // ".example.com"
		host := o.Host
		if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return true
		}
	}
	return false
}

func wsReadLimitBytesEnv() int64 {
	v := strings.TrimSpace(os.Getenv("ZIFLO_WS_READ_LIMIT_BYTES"))
	if v == "" {
		return 1 << 20
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		log.Printf("[CONFIG] ZIFLO_WS_READ_LIMIT_BYTES=%q is not a positive int; treating as %d", v, int64(1<<20))
		return 1 << 20
	}
	return n
}

func wsIdleTimeoutEnv() time.Duration {
	v := strings.TrimSpace(os.Getenv("ZIFLO_WS_IDLE_TIMEOUT_SECONDS"))
	if v == "" {
		return 75 * time.Second
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("[CONFIG] ZIFLO_WS_IDLE_TIMEOUT_SECONDS=%q is not a positive int; treating as 75", v)
		return 75 * time.Second
	}
	return time.Duration(n) * time.Second
}

func maxSessionsPerIPEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_MAX_SESSIONS_PER_IP"))
	if v == "" {
		return 8
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("[CONFIG] ZIFLO_MAX_SESSIONS_PER_IP=%q is not a positive int; treating as 8", v)
		return 8
	}
	return n
}

func maxTotalSessionsEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_MAX_TOTAL_SESSIONS"))
	if v == "" {
		return 256
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("[CONFIG] ZIFLO_MAX_TOTAL_SESSIONS=%q is not a positive int; treating as 256", v)
		return 256
	}
	return n
}

// Enhancement triggers. See Config.EnhancementTrigger.
const (
	EnhancementTriggerMismatch           = "mismatch"
	EnhancementTriggerCorrectedOrCorrect = "corrected-or-correct"
	EnhancementTriggerAlways             = "always"
	EnhancementTriggerOff                = "off"
)

// enhancementTriggerEnv reads ZIFLO_ENHANCEMENT_TRIGGER. Unknown values fall
// back to the cheapest safe policy rather than to "always", so a typo cannot
// silently double the per-turn cost.
func enhancementTriggerEnv() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_ENHANCEMENT_TRIGGER"))) {
	case EnhancementTriggerAlways:
		return EnhancementTriggerAlways
	case EnhancementTriggerCorrectedOrCorrect:
		return EnhancementTriggerCorrectedOrCorrect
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

// --- Phase 2 budgeting knobs ------------------------------------------------
// Documented config keys:
//   ZIFLO_TPM_CEILING (default 67000): tokens-per-minute ceiling for one API
//     key. Shared-key stage uses the platform key ceiling; BYOK stages set
//     this per key tier (some tiers are lower than 67k, some lack the model).
//   ZIFLO_TPM_SAFETY_PCT (default 15): headroom reserved under the ceiling.
//   ZIFLO_TPM_MIN_SPACING_MS (default 0): minimum gap between admitted
//     enhancement passes.
//   ZIFLO_V2_BUDGET_PCT (default 20): max share of the effective budget that
//     enhancement passes may consume, so v2 never starves conversation
//     replies or v1 corrections.
//   ZIFLO_V2_MAX_CONCURRENT (default 2): max in-flight enhancement passes.
//   ZIFLO_ENHANCEMENT_POOL (default off): reuse enhancement connections
//     per user session (Phase 5, behind flag until measured).

func tpmCeilingEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_TPM_CEILING"))
	if v == "" {
		return 67000
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("[CONFIG] ZIFLO_TPM_CEILING=%q is not a positive int; treating as 67000", v)
		return 67000
	}
	return n
}

func tpmSafetyPctEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_TPM_SAFETY_PCT"))
	if v == "" {
		return 15
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 90 {
		log.Printf("[CONFIG] ZIFLO_TPM_SAFETY_PCT=%q is not 0-90; treating as 15", v)
		return 15
	}
	return n
}

func tpmMinSpacingMsEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_TPM_MIN_SPACING_MS"))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		log.Printf("[CONFIG] ZIFLO_TPM_MIN_SPACING_MS=%q is not >= 0; treating as 0", v)
		return 0
	}
	return n
}

func v2BudgetPctEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_V2_BUDGET_PCT"))
	if v == "" {
		return 20
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 || n > 100 {
		log.Printf("[CONFIG] ZIFLO_V2_BUDGET_PCT=%q is not 1-100; treating as 20", v)
		return 20
	}
	return n
}

func v2MaxConcurrentEnv() int {
	v := strings.TrimSpace(os.Getenv("ZIFLO_V2_MAX_CONCURRENT"))
	if v == "" {
		return 2
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("[CONFIG] ZIFLO_V2_MAX_CONCURRENT=%q is not positive; treating as 2", v)
		return 2
	}
	return n
}

func enhancementPoolEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_ENHANCEMENT_POOL"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
