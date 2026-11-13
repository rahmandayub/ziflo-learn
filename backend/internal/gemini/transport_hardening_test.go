package gemini

import (
	"strings"
	"testing"
	"time"
)

// An API key must never survive in an error that reaches a log or a panic
// value. The old path panicked with the full dial URL, key included.
func TestValidateEndpointForDialDoesNotEchoTheKey(t *testing.T) {
	_, err := validateEndpointForDial("wss://evil.example.com/ws?key=AIzaFAKEKEY1234567890")
	if err == nil {
		t.Fatal("a non-Live endpoint must be rejected")
	}
	if strings.Contains(err.Error(), "AIza") {
		t.Fatalf("error leaks the API key: %v", err)
	}
	if strings.Contains(err.Error(), "key=") {
		t.Fatalf("error leaks the credential parameter: %v", err)
	}
}

func TestValidateEndpointForDialAcceptsTheLiveEndpoint(t *testing.T) {
	key := "AIzaFAKEKEY1234567890"
	ep, err := validateEndpointForDial("wss://generativelanguage.googleapis.com/ws/" +
		"google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key=" + key)
	if err != nil {
		t.Fatalf("live endpoint rejected: %v", err)
	}
	if !strings.Contains(ep, key) {
		t.Fatal("valid endpoint must be returned unchanged to the dialer")
	}
}

// Idle keys must not accumulate forever: BYOK creates one bucket per key.
func TestPerKeyLimiterEvictsIdleKeys(t *testing.T) {
	l := NewPerKeyLimiter(RateLimitConfig{})
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }

	l.Record("k1", 100, false)
	l.Record("k2", 100, false)
	l.lastAdmit["k1"] = now
	l.lastAdmit["k2"] = now
	if len(l.buckets) != 2 {
		t.Fatalf("buckets = %d, want 2", len(l.buckets))
	}

	// Advance past the idle TTL and the sweep interval, then touch a new key.
	now = now.Add(2 * time.Hour)
	l.Record("k3", 100, false)

	if _, ok := l.buckets["k1"]; ok {
		t.Error("idle bucket k1 must be evicted")
	}
	if _, ok := l.buckets["k2"]; ok {
		t.Error("idle bucket k2 must be evicted")
	}
	if _, ok := l.buckets["k3"]; !ok {
		t.Error("active bucket k3 must be kept")
	}
	if _, ok := l.lastAdmit["k1"]; ok {
		t.Error("idle lastAdmit entry must be evicted")
	}
}
