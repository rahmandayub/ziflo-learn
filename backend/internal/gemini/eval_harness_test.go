package gemini

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Pacing
// ---------------------------------------------------------------------------

// rateLimit is the harness's token budget. The default of 67k/min is the
// observed ceiling on the evaluation key; override with ZIFLO_EVAL_TPM.
type rateLimit struct {
	tokensPerMin int
	// minInterval enforces a human-plausible cadence regardless of budget.
	// Even with headroom, firing turns faster than this is not representative
	// of the product being measured.
	minInterval time.Duration
}

func rateLimitFromEnv() rateLimit {
	rl := rateLimit{tokensPerMin: 67_000, minInterval: 2500 * time.Millisecond}
	if v := os.Getenv("ZIFLO_EVAL_TPM"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			rl.tokensPerMin = n
		}
	}
	if v := os.Getenv("ZIFLO_EVAL_MIN_INTERVAL_MS"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 {
			rl.minInterval = time.Duration(n) * time.Millisecond
		}
	}
	return rl
}

// rateLimiter is a token-bucket over a one-minute window. It is deliberately
// simple: it keeps a ring of (time, tokens) samples from the last 60s and
// waits until admitting another turn would keep the window under budget.
type rateLimiter struct {
	cfg     rateLimit
	lastEnd time.Time
	window  []tokenSample
}

type tokenSample struct {
	at     time.Time
	tokens int
}

func newRateLimiter(cfg rateLimit) *rateLimiter {
	return &rateLimiter{cfg: cfg}
}

func (r *rateLimiter) describe() string {
	return fmt.Sprintf("budget %d tokens/min, min interval %s", r.cfg.tokensPerMin, r.cfg.minInterval)
}

// used returns tokens recorded in the trailing minute.
func (r *rateLimiter) used(now time.Time) int {
	cutoff := now.Add(-time.Minute)
	total := 0
	for _, s := range r.window {
		if s.at.After(cutoff) {
			total += s.tokens
		}
	}
	return total
}

// wait blocks until the next turn is admissible on both axes.
func (r *rateLimiter) wait() {
	if !r.lastEnd.IsZero() {
		if d := r.cfg.minInterval - time.Since(r.lastEnd); d > 0 {
			time.Sleep(d)
		}
	}
	// Budget axis: if the trailing minute is full, wait for the oldest sample
	// to age out rather than sleeping a fixed amount.
	for {
		now := time.Now()
		// Trim samples older than the window so the slice cannot grow forever.
		cutoff := now.Add(-time.Minute)
		kept := r.window[:0]
		for _, s := range r.window {
			if s.at.After(cutoff) {
				kept = append(kept, s)
			}
		}
		r.window = kept

		if r.used(now)+r.estimateNext() <= r.cfg.tokensPerMin || len(r.window) == 0 {
			return
		}
		// Sleep until the oldest sample falls out of the window.
		oldest := r.window[0].at
		sleep := time.Until(oldest.Add(time.Minute)) + 100*time.Millisecond
		if sleep < 200*time.Millisecond {
			sleep = 200 * time.Millisecond
		}
		time.Sleep(sleep)
	}
}

// estimateNext is a conservative guess at the next turn's cost, so the limiter
// does not admit a turn that will immediately blow the budget. Falls back to
// 4,000 tokens (the measured v2 cost) before any sample exists.
func (r *rateLimiter) estimateNext() int {
	if len(r.window) == 0 {
		return 4_000
	}
	sum := 0
	for _, s := range r.window {
		sum += s.tokens
	}
	avg := sum / len(r.window)
	if avg < 1 {
		return 4_000
	}
	// 10% headroom: token counts vary with the reply length.
	return avg + avg/10
}

// record adds one completed turn's token cost.
func (r *rateLimiter) record(tokens int) {
	r.lastEnd = time.Now()
	if tokens > 0 {
		r.window = append(r.window, tokenSample{at: r.lastEnd, tokens: tokens})
	}
}

// penalize adds a synthetic cost so a rate-limited turn pushes the next
// admissible turn further out.
func (r *rateLimiter) penalize() {
	r.window = append(r.window, tokenSample{at: time.Now(), tokens: r.estimateNext()})
}

// isRateLimit reports whether a provider error is quota/throughput pressure
// rather than a defect in the request or the model's behaviour.
func isRateLimit(e any) bool {
	b, _ := json.Marshal(e)
	s := strings.ToLower(string(b))
	for _, marker := range []string{
		"resource_exhausted", "resource exhausted", "rate limit", "rate_limit",
		"quota", "too many requests", "429", "exceeded",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}
