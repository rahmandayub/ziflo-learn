// backend/internal/session/backoff_test.go
package session

import (
	"testing"
	"time"
)

// Retries must be jittered: after a provider reset, every client reconnects on
// the same schedule and they collide (DEBUGGING-STANDARDS ERR-12).
func TestBackoffIsJittered(t *testing.T) {
	base := time.Second
	var sawDifference bool
	prev := jitter(base, 1)
	for i := 0; i < 20; i++ {
		got := jitter(base, 1)
		if got != prev {
			sawDifference = true
			break
		}
	}
	if !sawDifference {
		t.Error("jitter must vary the delay between calls")
	}
}

// Jitter must stay within the documented bounds: [base, base+base/2). A delay
// below base would retry faster than the policy allows.
func TestBackoffStaysWithinBounds(t *testing.T) {
	base := time.Second
	for i := 0; i < 200; i++ {
		got := jitter(base, 1)
		if got < base {
			t.Fatalf("jitter went below base: %v < %v", got, base)
		}
		if got >= base+base/2 {
			t.Fatalf("jitter exceeded base+50%%: %v", got)
		}
	}
}

// A zero or negative base must not produce a negative delay.
func TestBackoffHandlesZeroBase(t *testing.T) {
	if got := jitter(0, 1); got < 0 {
		t.Errorf("zero base produced a negative delay: %v", got)
	}
}

// The retry schedule must be data, not an inline slice, so it is reviewable and
// testable (ERR-10).
func TestReconnectPolicyIsData(t *testing.T) {
	p := DefaultReconnectPolicy()
	if len(p.Delays) == 0 {
		t.Fatal("policy must declare its delays")
	}
	if p.MaxAttempts() != len(p.Delays) {
		t.Errorf("MaxAttempts must derive from the schedule, got %d", p.MaxAttempts())
	}
	// Delays must be non-decreasing, or a later retry would be more eager than
	// an earlier one.
	for i := 1; i < len(p.Delays); i++ {
		if p.Delays[i] < p.Delays[i-1] {
			t.Errorf("delays must be non-decreasing: %v", p.Delays)
		}
	}
}

// DelayFor must apply jitter and stay within [base, base+50%).
func TestPolicyDelayForAppliesJitter(t *testing.T) {
	p := DefaultReconnectPolicy()
	for attempt := 0; attempt < p.MaxAttempts(); attempt++ {
		base := p.Delays[attempt]
		got := p.DelayFor(attempt)
		if got < base || got >= base+base/2 {
			t.Errorf("attempt %d: delay %v outside [%v,%v)", attempt, got, base, base+base/2)
		}
	}
}

// An out-of-range attempt must not panic; it clamps to the last delay.
func TestPolicyDelayForClamps(t *testing.T) {
	p := DefaultReconnectPolicy()
	if got := p.DelayFor(999); got < p.Delays[len(p.Delays)-1] {
		t.Errorf("out-of-range attempt must clamp to the final delay, got %v", got)
	}
}
