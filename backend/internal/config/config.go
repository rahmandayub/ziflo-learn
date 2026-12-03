package config

import (
	"fmt"
	"log"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
)

// originsSource identifies which variable supplied the effective origin list.
type originsSource uint8

const (
	originsDefault   originsSource = iota // localhost defaults, nothing configured
	originsLegacy                         // legacy ALLOWED_ORIGINS (dev-only)
	originsCanonical                      // ZIFLO_ALLOWED_ORIGINS
)

type Config struct {
	Port          string
	GeminiAPIKey  string
	GeminiModel   string
	VoiceName     string
	DefaultAccent string
	// gemini-4-live v1beta capabilities
	ThinkingLevel            string
	AnalysisThinkingLevel    string
	EnableAffectiveDialog    bool
	EnableAudioTranscription bool
	AllowedOrigins           []string
	// cookieSecureRaw is the literal ZIFLO_COOKIE_SECURE value. Production
	// requires exactly "1"; the truthy CookieSecure above drives cookie flags.
	cookieSecureRaw string
	// originsSrc records which variable supplied the effective origin list.
	// Production only accepts originsCanonical; the legacy variable is a
	// dev-only fallback.
	originsSrc originsSource
	// originsKey is the env var the effective list came from, used only so
	// diagnostics name the variable the operator actually set.
	originsKey     string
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

	// --- Auth session + Postgres (Phase 2 P1) -------------------------------
	// DatabaseURL is the Postgres DSN. Empty means no DB is configured;
	// production refuses to start without it (wired in main.go by a later
	// task). Env ZIFLO_DATABASE_URL.
	DatabaseURL string
	// Env has no default: unset or any value other than "dev" is treated as
	// production (fail-closed). Env ZIFLO_ENV.
	Env string
	// CookieSecure controls the Secure flag on the session cookie. It is
	// never inferred from request TLS (reverse proxies hide it); production
	// requires ZIFLO_COOKIE_SECURE=1. Env ZIFLO_COOKIE_SECURE.
	CookieSecure bool
	// Google OAuth client config. When unset, /auth/google/* returns 503
	// oauth_not_configured and email+password still works.
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	// --- Email verification -----------------------------------------------
	// SMTPAddr and SMTPFrom together switch signup verification on. Both empty
	// means off (dev, tests): accounts stay unverified and nothing is sent.
	// Setting one without the other refuses startup, because a half-configured
	// mailer silently stops verification for every new user.
	SMTPAddr        string
	SMTPUsername    string
	SMTPPassword    string
	SMTPFrom        string
	SMTPImplicitTLS bool
	// DailyCallsPerUser caps started calls per user per UTC day (default 50).
	DailyCallsPerUser int
	// MaxCallSeconds caps one call duration, enforced server-side by closing
	// the session at the cap (default 900).
	MaxCallSeconds int
	// DailyCallMinutes caps summed call minutes per user per UTC day,
	// summed from call_usage.call_seconds (default 240).
	DailyCallMinutes int
	// DailyCallsGlobal is an optional process-wide daily circuit breaker
	// (default 0 = off).
	DailyCallsGlobal int
	// RegisterPerIPPerHour caps registrations per source IP per hour
	// (default 3, so NAT'd classrooms and CI can raise it). Env
	// ZIFLO_REGISTER_PER_IP_PER_HOUR.
	RegisterPerIPPerHour int
	// TrustedProxyCIDR, when set, is the only network allowed to supply
	// X-Forwarded-For for clientIP. An unparsable value halts startup
	// (fail-closed, wired in a later task). Env ZIFLO_TRUSTED_PROXY_CIDR.
	TrustedProxyCIDR string
	// AllowNoOrigin exists only for tests/tools: it accepts WS upgrades with
	// a missing Origin. Production refuses to start with it set. Env
	// ZIFLO_ALLOW_NO_ORIGIN=1.
	AllowNoOrigin bool
	// SeedPassword supplies the password hashed by the test seeder
	// (cmd/seed). Required in the environment — never committed. Env
	// ZIFLO_SEED_PASSWORD.
	SeedPassword string

	// --- BYOK: per-user credentials ------------------------------------------
	// Pure BYOK: GeminiAPIKey above is a development-only convenience and is
	// never used for a browser call. Production refuses to start with a
	// platform key set, so no deploy can silently spend the operator's quota.
	// KeyEncryptionKey is the base64 AES-256 KEK that seals each user key at
	// rest (internal/auth/secretbox.go). Required outside dev; a malformed
	// value halts startup in every environment. Env ZIFLO_KEY_ENCRYPTION_KEY.
	KeyEncryptionKey string
	// StaticDir, when set, is the directory holding the pre-rendered Nuxt
	// build (".output/public"). The Go server then serves the SPA alongside
	// the API on one origin, so the session cookie and /ws/live stay
	// same-origin. Empty serves the API only (dev uses the Nuxt dev server).
	// Env ZIFLO_STATIC_DIR.
	StaticDir string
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

	// ZIFLO_ALLOWED_ORIGINS (exported by `make dev-backend`) takes
	// precedence; ALLOWED_ORIGINS is the legacy fallback.
	originsKey := "ZIFLO_ALLOWED_ORIGINS"
	originsSrc := originsCanonical
	originsRaw := strings.TrimSpace(os.Getenv("ZIFLO_ALLOWED_ORIGINS"))
	if originsRaw == "" {
		originsKey = "ALLOWED_ORIGINS"
		originsSrc = originsLegacy
		originsRaw = strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	}
	allowedOrigins := normalizeOrigins([]string{"http://localhost:3000", "http://127.0.0.1:3000"})
	usingDefaultOrigins := true
	if originsValue := originsRaw; originsValue != "" {
		allowedOrigins = normalizeOrigins(splitOrigins(originsValue))
		usingDefaultOrigins = false
		if len(allowedOrigins) == 0 {
			// Fail closed and say so: a typo must not widen access, and it must
			// not look like a healthy deploy while every browser is rejected.
			log.Printf("[CONFIG] ERROR: %s=%q contains no usable origin; every browser WebSocket origin will be rejected",
				originsKey, obs.SanitizeField(originsValue, 128))
		}
	}
	if usingDefaultOrigins {
		originsSrc = originsDefault
		// Deploy safety: localhost-only defaults reject every prod browser Origin.
		// Fail-open for local dev, but warn loudly so copy-paste deploys set
		// the origin variable that is actually in effect.
		log.Printf("[CONFIG] WARNING: using default localhost ALLOWED_ORIGINS. Set %s to your deployed frontend origin in prod (e.g. https://app.example.com).", originsKey)
	}

	return &Config{
		Port:                     port,
		GeminiAPIKey:             os.Getenv("GEMINI_API_KEY"),
		GeminiModel:              geminiModel,
		VoiceName:                voiceName,
		DefaultAccent:            defaultAccentEnv(),
		ThinkingLevel:            thinkingLevelEnv("ZIFLO_THINKING_LEVEL", "MINIMAL"),
		AnalysisThinkingLevel:    thinkingLevelEnv("ZIFLO_ANALYSIS_THINKING_LEVEL", "LOW"),
		EnableAffectiveDialog:    boolEnvDefault("ZIFLO_AFFECTIVE_DIALOG", false),
		EnableAudioTranscription: boolEnvDefault("ZIFLO_AUDIO_TRANSCRIPTION", true),
		AllowedOrigins:           allowedOrigins,
		cookieSecureRaw:          os.Getenv("ZIFLO_COOKIE_SECURE"),
		originsSrc:               originsSrc,
		originsKey:               originsKey,
		// Guardrails for unauthenticated LAN/dev proxy: prevent quota burn.
		MaxTextLen:           500,
		MaxAudioBytes:        65536,
		MaxSessionMins:       30,
		Debug:                isDebugEnabled(),
		CorrectionMode:       correctionMode(),
		FeedbackProfile:      feedbackProfileEnv(),
		EnhancementTrigger:   enhancementTriggerEnv(),
		FeedbackRollout:      feedbackRolloutEnv(),
		FeedbackKillSwitch:   feedbackKillSwitchEnv(),
		TPMCeiling:           tpmCeilingEnv(),
		TPMSafetyPct:         tpmSafetyPctEnv(),
		TPMMinSpacingMs:      tpmMinSpacingMsEnv(),
		V2BudgetPct:          v2BudgetPctEnv(),
		V2MaxConcurrent:      v2MaxConcurrentEnv(),
		EnhancementPool:      enhancementPoolEnv(),
		WSReadLimitBytes:     wsReadLimitBytesEnv(),
		WSIdleTimeout:        wsIdleTimeoutEnv(),
		MaxSessionsPerIP:     maxSessionsPerIPEnv(),
		MaxTotalSessions:     maxTotalSessionsEnv(),
		ClientToken:          strings.TrimSpace(os.Getenv("ZIFLO_CLIENT_TOKEN")),
		MetricsToken:         strings.TrimSpace(os.Getenv("ZIFLO_METRICS_TOKEN")),
		DatabaseURL:          strings.TrimSpace(os.Getenv("ZIFLO_DATABASE_URL")),
		Env:                  strings.TrimSpace(os.Getenv("ZIFLO_ENV")),
		CookieSecure:         boolEnv("ZIFLO_COOKIE_SECURE"),
		GoogleClientID:       strings.TrimSpace(os.Getenv("ZIFLO_GOOGLE_CLIENT_ID")),
		GoogleClientSecret:   strings.TrimSpace(os.Getenv("ZIFLO_GOOGLE_CLIENT_SECRET")),
		GoogleRedirectURL:    strings.TrimSpace(os.Getenv("ZIFLO_GOOGLE_REDIRECT_URL")),
		SMTPAddr:             strings.TrimSpace(os.Getenv("ZIFLO_SMTP_ADDR")),
		SMTPUsername:         strings.TrimSpace(os.Getenv("ZIFLO_SMTP_USERNAME")),
		SMTPPassword:         os.Getenv("ZIFLO_SMTP_PASSWORD"),
		SMTPFrom:             strings.TrimSpace(os.Getenv("ZIFLO_SMTP_FROM")),
		SMTPImplicitTLS:      smtpImplicitTLS(strings.TrimSpace(os.Getenv("ZIFLO_SMTP_ADDR"))),
		DailyCallsPerUser:    intEnv("ZIFLO_DAILY_CALLS_PER_USER", 50, 1, 0),
		MaxCallSeconds:       intEnv("ZIFLO_MAX_CALL_SECONDS", 900, 1, 0),
		DailyCallMinutes:     intEnv("ZIFLO_DAILY_CALL_MINUTES", 240, 1, 0),
		DailyCallsGlobal:     intEnv("ZIFLO_DAILY_CALLS_GLOBAL", 0, 0, 0),
		RegisterPerIPPerHour: intEnv("ZIFLO_REGISTER_PER_IP_PER_HOUR", 3, 1, 0),
		TrustedProxyCIDR:     strings.TrimSpace(os.Getenv("ZIFLO_TRUSTED_PROXY_CIDR")),
		AllowNoOrigin:        boolEnv("ZIFLO_ALLOW_NO_ORIGIN"),
		SeedPassword:         os.Getenv("ZIFLO_SEED_PASSWORD"),
		KeyEncryptionKey:     strings.TrimSpace(os.Getenv("ZIFLO_KEY_ENCRYPTION_KEY")),
		StaticDir:            strings.TrimSpace(os.Getenv("ZIFLO_STATIC_DIR")),
	}
}

// ParseTrustedProxyCIDR parses ZIFLO_TRUSTED_PROXY_CIDR into the networks
// allowed to supply X-Forwarded-For for clientIP. Empty means direct
// connections only (no proxy trusted). A comma-separated list is accepted.
// ANY unparsable entry is an error: startup must halt fail-closed (wired in
// main by Task 13), never silently fall back to direct-peer mode.
func ParseTrustedProxyCIDR(raw string) ([]*net.IPNet, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var out []*net.IPNet
	for _, part := range strings.Split(trimmed, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		_, ipNet, err := net.ParseCIDR(p)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", p, err)
		}
		out = append(out, ipNet)
	}
	return out, nil
}

// TrustedProxies parses c.TrustedProxyCIDR (see ParseTrustedProxyCIDR).
func (c *Config) TrustedProxies() ([]*net.IPNet, error) {
	return ParseTrustedProxyCIDR(c.TrustedProxyCIDR)
}

// Validate enforces the fail-closed startup contract. main() calls it before
// opening a listener so an unsafe deployment dies at startup instead of
// running with auth silently disabled.
//
// ZIFLO_ENV has no default: only the literal "dev" is development; unset or
// any other value is production and gets every gate below. The unparsable-CIDR
// check applies in every environment because trusting the wrong network (or
// silently trusting none) corrupts client-IP based controls either way.
// smtpImplicitTLS reads ZIFLO_SMTP_TLS and falls back to the port: 465 speaks
// TLS from the first byte, everything else starts plaintext and upgrades.
func smtpImplicitTLS(addr string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZIFLO_SMTP_TLS"))) {
	case "implicit", "tls", "ssl":
		return true
	case "starttls", "plain":
		return false
	}
	return strings.HasSuffix(addr, ":465")
}

// MailerConfigured reports whether signup verification can send mail. Both the
// endpoint and the sender are required: one without the other is a typo, not a
// configuration.
func (c *Config) MailerConfigured() bool {
	return strings.TrimSpace(c.SMTPAddr) != "" && strings.TrimSpace(c.SMTPFrom) != ""
}

// PrimaryOrigin is the origin absolute links in email must use. A public https
// origin wins over the localhost defaults, so a dev config still produces a
// clickable loopback link instead of an empty one.
func (c *Config) PrimaryOrigin() string {
	for _, o := range c.AllowedOrigins {
		if strings.HasPrefix(o, "https://") && !strings.Contains(o, "localhost") && !strings.Contains(o, "127.0.0.1") {
			return strings.TrimSuffix(o, "/")
		}
	}
	if len(c.AllowedOrigins) > 0 {
		return strings.TrimSuffix(c.AllowedOrigins[0], "/")
	}
	return ""
}

func (c *Config) Validate() error {
	if _, err := c.TrustedProxies(); err != nil {
		return fmt.Errorf("config: invalid ZIFLO_TRUSTED_PROXY_CIDR: %w", err)
	}
	// Email verification is optional, but half of it is always a mistake.
	if (strings.TrimSpace(c.SMTPAddr) == "") != (strings.TrimSpace(c.SMTPFrom) == "") {
		return fmt.Errorf("config: ZIFLO_SMTP_ADDR and ZIFLO_SMTP_FROM must be set together")
	}
	if c.MailerConfigured() {
		if _, _, err := net.SplitHostPort(c.SMTPAddr); err != nil {
			return fmt.Errorf("config: ZIFLO_SMTP_ADDR must be host:port: %w", err)
		}
		if _, err := mail.ParseAddress(c.SMTPFrom); err != nil {
			return fmt.Errorf("config: ZIFLO_SMTP_FROM must be an address: %w", err)
		}
	}
	// The KEK is validated at startup by cmd/server (auth.ValidateKeyEncryptionKey).
	// config cannot import auth: auth -> session -> config would cycle.
	if c.Env == "dev" {
		return nil
	}
	// Pure BYOK: a deployed instance must not carry a platform credential.
	// Startup refuses one so an operator cannot accidentally serve calls on
	// their own quota after flipping BYOK on.
	if c.GeminiAPIKey != "" {
		return fmt.Errorf("config: GEMINI_API_KEY must not be set outside dev (pure BYOK: each user supplies their own key)")
	}
	if c.KeyEncryptionKey == "" {
		return fmt.Errorf("config: ZIFLO_KEY_ENCRYPTION_KEY is required outside dev")
	}
	if c.DatabaseURL == "" {
		return fmt.Errorf("config: ZIFLO_DATABASE_URL is required outside dev")
	}
	if strings.TrimSpace(c.cookieSecureRaw) != "1" {
		return fmt.Errorf("config: ZIFLO_COOKIE_SECURE must be 1 outside dev")
	}
	if c.AllowNoOrigin {
		return fmt.Errorf("config: ZIFLO_ALLOW_NO_ORIGIN must not be set outside dev")
	}
	if c.originsSrc != originsCanonical || len(c.AllowedOrigins) == 0 {
		// Legacy/empty/default all produce the same refusal: only the canonical
		// ZIFLO_ALLOWED_ORIGINS can satisfy the production gate.
		return fmt.Errorf("config: ZIFLO_ALLOWED_ORIGINS must be a non-empty origin list outside dev")
	}
	return nil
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

// boolEnvDefault reads a truthy/falsy ZIFLO_* flag with a default when unset.
func boolEnvDefault(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if v == "" {
		return def
	}
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func defaultAccentEnv() string {
	v := strings.TrimSpace(os.Getenv("ZIFLO_DEFAULT_ACCENT"))
	if v == "" {
		return "en-US"
	}
	return v
}

func thinkingLevelEnv(key, def string) string {
	switch strings.ToUpper(strings.TrimSpace(os.Getenv(key))) {
	case "MINIMAL", "LOW", "MEDIUM", "HIGH":
		return strings.ToUpper(strings.TrimSpace(os.Getenv(key)))
	default:
		return def
	}
}

// boolEnv reads a truthy ZIFLO_* flag. Anything other than an explicit
// truthy value stays false, so a typo can never enable a sensitive switch.
func boolEnv(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// intEnv reads a ZIFLO_* integer with a default. When min > 0 the value must
// be positive; when min is 0 the value must be >= 0 (so 0 can mean "off").
// max == 0 means no upper bound. Unparseable or out-of-range values fall back
// to def and log, so a typo can never silently change a cost control.
func intEnv(key string, def, min, max int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || (max > 0 && n > max) {
		log.Printf("[CONFIG] %s=%q is not a valid int; treating as %d", key, v, def)
		return def
	}
	return n
}

// LimiterConfig projects the token-budget knobs onto the values internal/gemini
// consumes. It exists so the server can build one process-wide limiter from
// configuration without importing the session package (which would cycle).
// Every field is already defaulted by LoadConfig, so no re-defaulting happens.
func (c *Config) LimiterConfig() (tpmCeiling, safetyPct, minSpacingMs, v2BudgetPct, v2MaxConcurrent int) {
	return c.TPMCeiling, c.TPMSafetyPct, c.TPMMinSpacingMs, c.V2BudgetPct, c.V2MaxConcurrent
}
