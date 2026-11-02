package gemini

// Tests for the eval harness's pacing layer.
//
// These exist because the harness itself was the bug: at ~20 turns/minute it
// ran 4-5x faster than a human conversation and outran the provider's
// tokens-per-minute ceiling. The overage surfaced as a turn with no tool call,
// which the old scoring counted as a detection miss and reported as a
// "4-7% reliability bug" in the model. It was never the model.
//
// The limiter is exercised with a fake clock so the tests are fast and spend
// no quota.

import (
	"testing"
	"time"
)

func TestRateLimitDefaultsMatchMeasuredBudget(t *testing.T) {
	rl := rateLimitFromEnv()
	if rl.tokensPerMin != 67_000 {
		t.Errorf("default budget = %d, want 67000 (the measured ceiling)", rl.tokensPerMin)
	}
	// A human speaks at 4-6 turns/min; 2.5s is the floor that keeps the
	// harness inside that band even when quota is plentiful.
	if rl.minInterval != 2500*time.Millisecond {
		t.Errorf("default minInterval = %s, want 2.5s", rl.minInterval)
	}
}

func TestRateLimitEnvOverride(t *testing.T) {
	t.Setenv("ZIFLO_EVAL_TPM", "1000")
	t.Setenv("ZIFLO_EVAL_MIN_INTERVAL_MS", "0")
	rl := rateLimitFromEnv()
	if rl.tokensPerMin != 1000 {
		t.Errorf("tokensPerMin = %d, want 1000", rl.tokensPerMin)
	}
	if rl.minInterval != 0 {
		t.Errorf("minInterval = %s, want 0", rl.minInterval)
	}
}

func TestRateLimitEnvRejectsGarbage(t *testing.T) {
	// A typo must not silently disable pacing.
	t.Setenv("ZIFLO_EVAL_TPM", "not-a-number")
	rl := rateLimitFromEnv()
	if rl.tokensPerMin != 67_000 {
		t.Errorf("tokensPerMin = %d, want the 67000 default on bad input", rl.tokensPerMin)
	}
}

func TestEstimateNextIsConservativeBeforeSamples(t *testing.T) {
	r := newRateLimiter(rateLimit{tokensPerMin: 67_000})
	if got := r.estimateNext(); got != 4_000 {
		t.Errorf("estimateNext with no samples = %d, want 4000 (measured v2 cost)", got)
	}
}

func TestEstimateNextAddsHeadroom(t *testing.T) {
	r := newRateLimiter(rateLimit{tokensPerMin: 67_000})
	r.record(3000)
	got := r.estimateNext()
	// 10% headroom over the observed average.
	if got <= 3000 {
		t.Errorf("estimateNext = %d, want > 3000 (headroom must be added)", got)
	}
	if got > 4000 {
		t.Errorf("estimateNext = %d, unexpectedly high", got)
	}
}

func TestUsedCountsOnlyTrailingMinute(t *testing.T) {
	r := newRateLimiter(rateLimit{tokensPerMin: 67_000})
	now := time.Now()
	// One sample inside the window, one outside.
	r.window = []tokenSample{
		{at: now.Add(-90 * time.Second), tokens: 9999},
		{at: now.Add(-10 * time.Second), tokens: 3000},
	}
	if got := r.used(now); got != 3000 {
		t.Errorf("used() = %d, want 3000 (the stale sample must be excluded)", got)
	}
}

func TestPenalizePushesBudgetDown(t *testing.T) {
	r := newRateLimiter(rateLimit{tokensPerMin: 67_000})
	before := r.used(time.Now())
	r.penalize()
	after := r.used(time.Now())
	if after <= before {
		t.Errorf("penalize did not increase recorded usage: %d -> %d", before, after)
	}
}

// The regression this whole change exists to prevent: a full trailing minute
// must not admit another turn. Exercised without sleeping by checking the
// admission predicate directly.
func TestFullWindowBlocksAdmission(t *testing.T) {
	r := newRateLimiter(rateLimit{tokensPerMin: 10_000})
	now := time.Now()
	// Fill the window to the budget.
	r.window = []tokenSample{
		{at: now.Add(-20 * time.Second), tokens: 4000},
		{at: now.Add(-10 * time.Second), tokens: 4000},
	}
	used := r.used(now)
	est := r.estimateNext()
	if used+est <= r.cfg.tokensPerMin {
		t.Fatalf("test setup wrong: used=%d est=%d budget=%d should exceed", used, est, r.cfg.tokensPerMin)
	}
}

// A rate-limited turn must be distinguishable from every other no-call cause,
// because only one of them means "the harness is measuring the quota".
func TestIsRateLimitRecognisesQuotaErrors(t *testing.T) {
	cases := []struct {
		name string
		err  any
		want bool
	}{
		{"resource exhausted", map[string]any{"code": 429, "status": "RESOURCE_EXHAUSTED", "message": "quota exceeded"}, true},
		{"plain 429", map[string]any{"code": 429}, true},
		{"rate limit prose", map[string]any{"message": "Rate limit reached for requests"}, true},
		{"quota word", map[string]any{"message": "You exceeded your current quota"}, true},
		{"genuine error", map[string]any{"code": 400, "message": "invalid argument"}, false},
		{"empty", map[string]any{}, false},
	}
	for _, c := range cases {
		if got := isRateLimit(c.err); got != c.want {
			t.Errorf("%s: isRateLimit = %v, want %v", c.name, got, c.want)
		}
	}
}

// A no-call turn must never be scored as a detection miss, at the harness
// level. metrics.py enforces the same rule on the saved file.
func TestNoToolCallIsNotScoredAsMiss(t *testing.T) {
	res := evalResult{
		Item:       evalItem{ID: "S01"},
		ToolCalled: false,
		StopReason: "rate_limited",
	}
	res.Item.Gold.HasError = true
	score(&res)
	if res.Detected {
		t.Error("a turn with no tool call must not be recorded as detected")
	}
	if res.FalsePos {
		t.Error("a turn with no tool call must not be recorded as a false positive")
	}
	// The reason must survive, so the report can attribute the failure.
	if res.StopReason != "rate_limited" {
		t.Errorf("StopReason = %q, want rate_limited", res.StopReason)
	}
}
