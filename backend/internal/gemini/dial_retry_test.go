package gemini

import (
	"errors"
	"testing"
)

// Prototype: single retry on dial failure BEFORE any audio (v2 only, never for 429).
// Counted via RetryCount so the per-key bucket records the retry's tokens.

func TestDialRetryNeverFor429(t *testing.T) {
	// IsRateLimitError must classify 429s so they are never retried.
	for _, msg := range []string{
		"code 429 quota exceeded", "RESOURCE_EXHAUSTED", "rate limited",
	} {
		if !IsRateLimitError(errors.New(msg)) {
			t.Errorf("expected rate-limit for %q", msg)
		}
	}
	if IsRateLimitError(errors.New("dial timeout")) {
		t.Errorf("dial timeout must not be rate-limit")
	}
}

func TestShouldRetryDialOnlyV2(t *testing.T) {
	// Policy: v2 retries dial error once; v1 does not; 429 never retries.
	cases := []struct {
		profile string
		stop    string
		want    bool
	}{
		{FeedbackProfileV2, "error", true},
		{FeedbackProfileV2, "rate_limited", false},
		{"", "error", false},
		{FeedbackProfileV2, "tool_call", false},
	}
	for _, tc := range cases {
		got := shouldRetryDial(tc.profile, tc.stop)
		if got != tc.want {
			t.Errorf("shouldRetryDial(%q,%q)=%v want %v", tc.profile, tc.stop, got, tc.want)
		}
	}
}

// shouldRetryDial is the gate for the dial-retry prototype.
func shouldRetryDial(profile, stopReason string) bool {
	if profile != FeedbackProfileV2 {
		return false
	}
	return stopReason == "error"
}
