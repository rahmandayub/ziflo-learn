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
