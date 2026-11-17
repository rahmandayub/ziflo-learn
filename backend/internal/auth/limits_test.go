package auth

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"ziflo/backend/internal/config"
)

// Per-(IP,email) 5/15min counts FAILED logins only: 5 failures refuse the
// 6th, and a success resets the bucket. A different email on the same IP is
// unaffected (the pair, not the IP or the email alone).
func TestLoginLimitCountsFailuresOnly(t *testing.T) {
	l := NewLimiter(3)
	ip := "203.0.113.7"
	email := "Victim@Example.com"

	for i := 0; i < 5; i++ {
		if !l.AllowLogin(ip, email) {
			t.Fatalf("failure %d: AllowLogin = false, want true", i+1)
		}
	}
	if l.AllowLogin(ip, email) {
		t.Fatal("6th failure: AllowLogin = true, want false (5/15min)")
	}
	if !l.AllowLogin(ip, "other@example.com") {
		t.Fatal("different email on same IP must be unaffected")
	}

	// A success resets the bucket: the next failure is allowed again.
	l.RecordLoginSuccess(ip, email)
	if !l.AllowLogin(ip, email) {
		t.Fatal("after success: AllowLogin = false, want true (bucket reset)")
	}

	// The pair key is case-insensitive so case variants cannot bypass it.
	l2 := NewLimiter(3)
	for i := 0; i < 5; i++ {
		l2.AllowLogin(ip, email)
	}
	if l2.AllowLogin(ip, "victim@example.com") {
		t.Fatal("case variant must share the pair bucket")
	}
}

// Register has its own per-IP bucket at the configured N/hour rate, with
// idle buckets evicted after one hour.
func TestRegisterBucketUsesConfiguredRate(t *testing.T) {
	now := time.Now()
	l := NewLimiterWithClock(1, func() time.Time { return now })
	ip := "198.51.100.9"

	if !l.AllowRegister(ip) {
		t.Fatal("first register: AllowRegister = false, want true (limit 1)")
	}
	if l.AllowRegister(ip) {
		t.Fatal("second register: AllowRegister = true, want false (limit 1)")
	}

	// After one hour idle the bucket evicts and the IP is admitted again.
	now = now.Add(2 * time.Hour)
	if !l.Allow("192.0.2.99") {
		t.Fatal("unrelated IP must be allowed")
	}
	if _, ok := l.register[ip]; ok {
		t.Fatal("idle register bucket must evict after one hour")
	}
	if !l.AllowRegister(ip) {
		t.Fatal("after idle eviction: AllowRegister = false, want true")
	}
}

// The client is the RIGHTMOST X-Forwarded-For entry that is not itself a
// trusted proxy when the peer is trusted; a forgeable leftmost entry is
// never taken blindly. Trusted proxy hops are stripped right to left, so a
// surviving untrusted entry is the client even when it sits leftmost.
func TestClientIPIgnoresForgedLeftmostXFF(t *testing.T) {
	_, cidr, err := net.ParseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("parse CIDR: %v", err)
	}
	trusted := []*net.IPNet{cidr}
	trustedReq := func(xff string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
		req.RemoteAddr = "10.0.0.99:4567" // trusted proxy
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		return req
	}

	if got := ClientIP(trustedReq("9.9.9.9, 1.2.3.4"), trusted); got != "1.2.3.4" {
		t.Fatalf("ClientIP = %q, want 1.2.3.4 (forged leftmost ignored)", got)
	}
	// 10.0.0.1 is a trusted proxy hop, not the client: it strips, leaving
	// the untrusted 1.2.3.4 even though it sits leftmost.
	if got := ClientIP(trustedReq("1.2.3.4, 10.0.0.1"), trusted); got != "1.2.3.4" {
		t.Fatalf("ClientIP = %q, want 1.2.3.4 (trusted hop stripped)", got)
	}

	// An untrusted peer cannot smuggle an identity via XFF.
	direct := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	direct.RemoteAddr = "203.0.113.9:1234"
	direct.Header.Set("X-Forwarded-For", "1.2.3.4, 10.0.0.1")
	if got := ClientIP(direct, trusted); got != "203.0.113.9" {
		t.Fatalf("untrusted peer ClientIP = %q, want 203.0.113.9", got)
	}

	// No XFF from a trusted proxy: the peer is the client.
	if got := ClientIP(trustedReq(""), trusted); got != "10.0.0.99" {
		t.Fatalf("no-XFF ClientIP = %q, want 10.0.0.99", got)
	}
}

// Multiple trusted proxy hops strip right to left; the first non-trusted
// entry is the client. When the whole chain is trusted, the last entry (the
// hop closest to the trusted peer) is returned.
func TestClientIPStripsMultipleTrustedProxies(t *testing.T) {
	_, cidr, err := net.ParseCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("parse CIDR: %v", err)
	}
	trusted := []*net.IPNet{cidr}

	req := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	req.RemoteAddr = "10.0.0.99:4567" // trusted proxy
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 10.0.0.5, 10.0.0.6")
	if got := ClientIP(req, trusted); got != "1.2.3.4" {
		t.Fatalf("multi-proxy ClientIP = %q, want 1.2.3.4", got)
	}

	allTrusted := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	allTrusted.RemoteAddr = "10.0.0.99:4567"
	allTrusted.Header.Set("X-Forwarded-For", "10.0.0.5, 10.0.0.6")
	if got := ClientIP(allTrusted, trusted); got != "10.0.0.6" {
		t.Fatalf("all-trusted ClientIP = %q, want 10.0.0.6 (fallback to last entry)", got)
	}
}

// An unparsable ZIFLO_TRUSTED_PROXY_CIDR must surface an error (startup
// refusal itself belongs to Task 13; parsing must fail here, never fall back
// silently to direct-peer mode).
func TestInvalidCIDRHaltsStartup(t *testing.T) {
	if _, err := config.ParseTrustedProxyCIDR("nonsense"); err == nil {
		t.Fatal("ParseTrustedProxyCIDR(nonsense) = nil error, want an error")
	}
	if _, err := config.ParseTrustedProxyCIDR("10.0.0.0/33"); err == nil {
		t.Fatal("ParseTrustedProxyCIDR(10.0.0.0/33) = nil error, want an error")
	}
	got, err := config.ParseTrustedProxyCIDR("10.0.0.0/8")
	if err != nil {
		t.Fatalf("ParseTrustedProxyCIDR(10.0.0.0/8): %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("valid CIDR parsed to %d nets, want 1", len(got))
	}
	if got, err := config.ParseTrustedProxyCIDR(""); err != nil || got != nil {
		t.Fatalf("empty CIDR = (%v, %v), want (nil, nil)", got, err)
	}
}

// The argon2 semaphore caps concurrent hash/verify work at 4; excess is
// rejected immediately, never queued unboundedly.
func TestSemaphoreCapsConcurrentArgon2(t *testing.T) {
	if Argon2MaxConcurrent != 4 {
		t.Fatalf("Argon2MaxConcurrent = %d, want 4", Argon2MaxConcurrent)
	}
	s := NewSemaphore(Argon2MaxConcurrent)
	ctx := context.Background()
	for i := 0; i < Argon2MaxConcurrent; i++ {
		if err := s.Acquire(ctx); err != nil {
			t.Fatalf("acquire %d: %v", i+1, err)
		}
	}
	if err := s.Acquire(ctx); err == nil {
		t.Fatal("5th acquire = nil error, want ErrSemaphoreFull")
	}
	s.Release()
	if err := s.Acquire(ctx); err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	for i := 0; i < Argon2MaxConcurrent; i++ {
		s.Release()
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Acquire(cancelled); err == nil {
		t.Fatal("acquire on cancelled context = nil error, want an error")
	}
}

// Per-user bucket exists for the future /me/* gates; it is a plain 10/min
// sliding window like the per-IP bucket.
func TestAllowUserLimitsPerMinute(t *testing.T) {
	l := NewLimiter(3)
	id := uuid.New()
	for i := 0; i < 10; i++ {
		if !l.AllowUser(id) {
			t.Fatalf("attempt %d: AllowUser = false, want true", i+1)
		}
	}
	if l.AllowUser(id) {
		t.Fatal("11th attempt: AllowUser = true, want false (10/min)")
	}
	if !l.AllowUser(uuid.New()) {
		t.Fatal("different user must be unaffected")
	}
}
