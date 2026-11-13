package gemini

// Production per-key token budgeting for the feedback pipeline.
//
// Same math as the harness pacer (benchkit.TokenPacer + live_eval rateLimiter):
// a rolling one-minute window of (time, tokens) samples, an estimate for the
// next turn, and admission only when estimate fits under budget. The harness
// sleeps; production never sleeps (it would stall audio) -- it degrades
// instead, in the order: drop enhancement -> fall back to v1 -> skip feedback.
//
// Keying: by SHA-256 hash of the API key, never the key itself. Under the
// shared-key stage every session hashes to the same bucket (one shared pool);
// under BYOK each user's key gets its own bucket. The same code serves both.
//
// Conversation priority: the main Live session (conversation + correction) is
// never gated. Only the optional v2 enhancement pass asks for admission, and
// it must leave room for a full main turn plus the safety margin. The v2
// sub-cap further guarantees enhancements cannot eat the shared pool.

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// Measured cost bases. The harness fallback is 4,000 tokens for a full Live
// turn (audio + retained context re-billing); the v2 enhancement pass re-measured
// ~1,500 tokens per call on gemini-3.8-live over the Live WebSocket API.
const (
	EstimateMainTurnTokens    = 4000
	EstimateEnhancementTokens = 1500
	DefaultTPMCeiling         = 67000
	DefaultTPMSafetyPct       = 15
	DefaultMinTurnSpacingMs   = 0
	DefaultV2BudgetPct        = 20
	DefaultV2MaxConcurrent    = 2
	safetyHeadroomNumerator   = 110
	safetyHeadroomDenominator = 100
)

// RateLimitConfig is the production budgeting knobs. All come from config
// (env) with the defaults above; zero values mean "use the default" so a
// missing env never disables protection by accident.
type RateLimitConfig struct {
	TPMCeiling       int
	SafetyPct        int
	MinTurnSpacingMs int
	V2BudgetPct      int
	V2MaxConcurrent  int
}

// WithDefaults fills zero values with the shipped defaults.
func (c RateLimitConfig) WithDefaults() RateLimitConfig {
	if c.TPMCeiling <= 0 {
		c.TPMCeiling = DefaultTPMCeiling
	}
	if c.SafetyPct <= 0 {
		c.SafetyPct = DefaultTPMSafetyPct
	}
	if c.SafetyPct > 90 {
		c.SafetyPct = 90
	}
	if c.V2BudgetPct <= 0 {
		c.V2BudgetPct = DefaultV2BudgetPct
	}
	if c.V2MaxConcurrent <= 0 {
		c.V2MaxConcurrent = DefaultV2MaxConcurrent
	}
	return c
}

// EffectiveBudget is the ceiling minus the safety margin: admission stops
// here, leaving headroom for in-flight turns and reply variance.
func (c RateLimitConfig) EffectiveBudget() int {
	c = c.WithDefaults()
	return c.TPMCeiling * (100 - c.SafetyPct) / 100
}

// V2Budget is the most enhancement tokens allowed in a trailing minute.
// Under the shared-key stage this is the global cap that keeps v2 from
// starving conversation replies and v1 corrections.
func (c RateLimitConfig) V2Budget() int {
	c = c.WithDefaults()
	return c.EffectiveBudget() * c.V2BudgetPct / 100
}

// KeyHash identifies a per-key bucket without ever storing the key.
func KeyHash(apiKey string) string {
	sum := sha256.Sum256([]byte(apiKey))
	return hex.EncodeToString(sum[:])[:16]
}

type perKeySample struct {
	at     time.Time
	tokens int
	v2     bool
}

// PerKeyLimiter is the production token bucket. One instance per process,
// shared by all sessions (the shared-key stage needs a global view).
type PerKeyLimiter struct {
	mu         sync.Mutex
	cfg        RateLimitConfig
	now        func() time.Time
	buckets    map[string][]perKeySample
	lastAdmit  map[string]time.Time
	inflightV2 int
	lastSweep  time.Time
}

// NewPerKeyLimiter builds a limiter from config. Zero config means defaults.
func NewPerKeyLimiter(cfg RateLimitConfig) *PerKeyLimiter {
	return &PerKeyLimiter{
		cfg:       cfg.WithDefaults(),
		now:       time.Now,
		buckets:   map[string][]perKeySample{},
		lastAdmit: map[string]time.Time{},
	}
}

const (
	// bucketIdleTTL is how long a key with no traffic is remembered. BYOK
	// creates one bucket per key, so without this the maps grow forever.
	bucketIdleTTL = 5 * time.Minute
	// sweepInterval throttles the eviction scan to once per interval.
	sweepInterval = time.Minute
)

// sweepLocked drops keys that have been idle past bucketIdleTTL. Called from
// every mutating entry point under the lock; the interval check keeps the cost
// off the hot path.
func (l *PerKeyLimiter) sweepLocked(now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < sweepInterval {
		return
	}
	l.lastSweep = now
	for hash, samples := range l.buckets {
		newest := time.Time{}
		for _, s := range samples {
			if s.at.After(newest) {
				newest = s.at
			}
		}
		if newest.IsZero() || now.Sub(newest) > bucketIdleTTL {
			delete(l.buckets, hash)
		}
	}
	for hash, at := range l.lastAdmit {
		if now.Sub(at) > bucketIdleTTL {
			delete(l.lastAdmit, hash)
		}
	}
}

// trim removes samples older than a minute for one bucket.
func (l *PerKeyLimiter) trimLocked(hash string, now time.Time) {
	cutoff := now.Add(-time.Minute)
	kept := l.buckets[hash][:0]
	for _, s := range l.buckets[hash] {
		if s.at.After(cutoff) {
			kept = append(kept, s)
		}
	}
	l.buckets[hash] = kept
}

func usedOf(samples []perKeySample, now time.Time, v2Only bool) int {
	cutoff := now.Add(-time.Minute)
	total := 0
	for _, s := range samples {
		if !s.at.After(cutoff) {
			continue
		}
		if v2Only && !s.v2 {
			continue
		}
		total += s.tokens
	}
	return total
}

// estimateNext mirrors the harness: rolling average + 10% headroom, with a
// conservative fallback before any sample exists.
func estimateNext(samples []perKeySample, now time.Time, fallback int) int {
	cutoff := now.Add(-time.Minute)
	sum, n := 0, 0
	for _, s := range samples {
		if s.at.After(cutoff) {
			sum += s.tokens
			n++
		}
	}
	if n == 0 {
		return fallback
	}
	avg := sum / n
	if avg < 1 {
		return fallback
	}
	return avg * safetyHeadroomNumerator / safetyHeadroomDenominator
}

// Record adds one completed call's token cost to the key's bucket.
// isV2 marks enhancement-pass tokens for the sub-cap.
func (l *PerKeyLimiter) Record(hash string, tokens int, isV2 bool) {
	if tokens <= 0 || hash == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	l.trimLocked(hash, now)
	l.buckets[hash] = append(l.buckets[hash], perKeySample{at: now, tokens: tokens, v2: isV2})
}

// Penalize records a synthetic enhancement-sized cost after a 429, pushing
// the next admission out without sleeping. Mirrors harness penalize().
func (l *PerKeyLimiter) Penalize(hash string) {
	if hash == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	l.trimLocked(hash, now)
	l.buckets[hash] = append(l.buckets[hash], perKeySample{at: now, tokens: EstimateEnhancementTokens, v2: true})
}

// AdmitEnhancement reports whether a v2 enhancement pass may start now.
// Conversation replies are never gated: this is only the optional layer, and
// it must leave room for a full main turn (priority) plus stay under the v2
// sub-cap (shared-pool guard). It also enforces minimum turn spacing and the
// global in-flight cap.
func (l *PerKeyLimiter) AdmitEnhancement(hash string) bool {
	if hash == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	l.trimLocked(hash, now)
	samples := l.buckets[hash]

	// Minimum turn spacing (human-plausible cadence guard).
	if spacing := time.Duration(l.cfg.WithDefaults().MinTurnSpacingMs) * time.Millisecond; spacing > 0 {
		if last, ok := l.lastAdmit[hash]; ok {
			if now.Sub(last) < spacing {
				return false
			}
		}
	}
	// Global in-flight guard: v2 must not pile up on the shared pool.
	if l.inflightV2 >= l.cfg.WithDefaults().V2MaxConcurrent {
		return false
	}
	eff := l.cfg.EffectiveBudget()
	v2cap := l.cfg.V2Budget()
	used := usedOf(samples, now, false)
	usedV2 := usedOf(samples, now, true)
	estMain := estimateNext(samples, now, EstimateMainTurnTokens)
	estV2 := EstimateEnhancementTokens
	// Priority: after admitting the enhancement, a full main turn must still
	// fit under the effective budget.
	if used+estV2+estMain > eff {
		return false
	}
	if usedV2+estV2 > v2cap {
		return false
	}
	l.lastAdmit[hash] = now
	l.inflightV2++
	return true
}

// ReleaseEnhancement frees one in-flight enhancement slot.
func (l *PerKeyLimiter) ReleaseEnhancement() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inflightV2 > 0 {
		l.inflightV2--
	}
}

// WouldAdmitEnhancement is the read-only admission check: same budget math
// as AdmitEnhancement but takes no slot and records nothing. The 429 path
// uses it to decide whether a 429 arrived "despite admission" (bucket had
// room, so the ceiling/safety estimates need retuning) versus on a full
// bucket (expected backpressure).
func (l *PerKeyLimiter) WouldAdmitEnhancement(hash string) bool {
	if hash == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	samples := l.buckets[hash]
	if spacing := time.Duration(l.cfg.WithDefaults().MinTurnSpacingMs) * time.Millisecond; spacing > 0 {
		if last, ok := l.lastAdmit[hash]; ok {
			if now.Sub(last) < spacing {
				return false
			}
		}
	}
	if l.inflightV2 >= l.cfg.WithDefaults().V2MaxConcurrent {
		return false
	}
	eff := l.cfg.EffectiveBudget()
	v2cap := l.cfg.V2Budget()
	used := usedOf(samples, now, false)
	usedV2 := usedOf(samples, now, true)
	estMain := estimateNext(samples, now, EstimateMainTurnTokens)
	estV2 := EstimateEnhancementTokens
	if used+estV2+estMain > eff {
		return false
	}
	return usedV2+estV2 <= v2cap
}

// DefaultPerKeyLimiter is the process-wide instance used by sessions.
var DefaultPerKeyLimiter = NewPerKeyLimiter(RateLimitConfig{})

// UsedTokens returns the total tokens recorded in the active rolling window for hash.
func (l *PerKeyLimiter) UsedTokens(hash string) int {
	if hash == "" {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweepLocked(now)
	l.trimLocked(hash, now)
	return usedOf(l.buckets[hash], now, false)
}
