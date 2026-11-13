// backend/internal/config/hardening_test.go
package config

import (
	"testing"
	"time"
)

// Origin matching is an access-control boundary, not a formatting detail.
// A trailing slash, mixed case or an empty CSV field must never turn a valid
// deploy into a silent total outage, and a wildcard must never widen to a
// lookalike domain.
func TestNormalizeOrigins(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"blank", "   ", nil},
		{"only separators", " , , ", nil},
		{"trailing slash", "https://app.example.com/", []string{"https://app.example.com"}},
		{"mixed case", "HTTPS://App.Example.COM", []string{"https://app.example.com"}},
		{"dedupe and order", "https://b.example.com, https://a.example.com, https://b.example.com", []string{"https://b.example.com", "https://a.example.com"}},
		{"wildcard kept", "https://*.example.com", []string{"https://*.example.com"}},
		{"non http scheme dropped", "file:///tmp/x, https://ok.example.com", []string{"https://ok.example.com"}},
		{"port preserved", "http://localhost:3000/", []string{"http://localhost:3000"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := normalizeOrigins(splitOrigins(c.in))
			if len(got) != len(c.want) {
				t.Fatalf("normalizeOrigins(%q) = %v, want %v", c.in, got, c.want)
			}
			for i := range c.want {
				if got[i] != c.want[i] {
					t.Fatalf("normalizeOrigins(%q) = %v, want %v", c.in, got, c.want)
				}
			}
		})
	}
}

func TestOriginAllowed(t *testing.T) {
	exact := []string{"https://app.example.com", "http://localhost:3000"}
	if !OriginAllowed(exact, "https://app.example.com") {
		t.Error("exact origin must be allowed")
	}
	if !OriginAllowed(exact, "https://App.Example.com/") {
		t.Error("origin must be compared after normalization")
	}
	if OriginAllowed(exact, "https://evil.example.com") {
		t.Error("unknown origin must be rejected")
	}
	if OriginAllowed(exact, "") {
		t.Error("empty origin (non-browser) is never an allowed origin")
	}
	if OriginAllowed(exact, "null") {
		t.Error("opaque origin must be rejected")
	}

	wild := []string{"https://*.example.com"}
	if !OriginAllowed(wild, "https://a.example.com") {
		t.Error("wildcard must match a subdomain")
	}
	if OriginAllowed(wild, "https://example.com") {
		t.Error("wildcard must not match the bare apex domain")
	}
	if OriginAllowed(wild, "https://a.example.com.evil.com") {
		t.Error("wildcard must not match a lookalike suffix")
	}
	if OriginAllowed(wild, "http://a.example.com") {
		t.Error("wildcard must respect the scheme")
	}
}

// Hardening knobs must ship with safe defaults: an operator who sets nothing
// still gets a bounded WebSocket frame, a bounded idle window and bounded
// session admission.
func TestHardeningDefaults(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("ZIFLO_WS_READ_LIMIT_BYTES", "")
	t.Setenv("ZIFLO_WS_IDLE_TIMEOUT_SECONDS", "")
	t.Setenv("ZIFLO_MAX_SESSIONS_PER_IP", "")
	t.Setenv("ZIFLO_MAX_TOTAL_SESSIONS", "")

	cfg := LoadConfig()
	if cfg.WSReadLimitBytes != 1<<20 {
		t.Errorf("WSReadLimitBytes = %d, want %d", cfg.WSReadLimitBytes, 1<<20)
	}
	if cfg.WSIdleTimeout != 75*time.Second {
		t.Errorf("WSIdleTimeout = %v, want 75s", cfg.WSIdleTimeout)
	}
	if cfg.MaxSessionsPerIP != 8 {
		t.Errorf("MaxSessionsPerIP = %d, want 8", cfg.MaxSessionsPerIP)
	}
	if cfg.MaxTotalSessions != 256 {
		t.Errorf("MaxTotalSessions = %d, want 256", cfg.MaxTotalSessions)
	}
}

func TestHardeningKnobsFromEnv(t *testing.T) {
	t.Setenv("ZIFLO_WS_READ_LIMIT_BYTES", "4096")
	t.Setenv("ZIFLO_WS_IDLE_TIMEOUT_SECONDS", "30")
	t.Setenv("ZIFLO_MAX_SESSIONS_PER_IP", "2")
	t.Setenv("ZIFLO_MAX_TOTAL_SESSIONS", "10")
	t.Setenv("ZIFLO_CLIENT_TOKEN", "s3cret")
	t.Setenv("ZIFLO_METRICS_TOKEN", "m3trics")

	cfg := LoadConfig()
	if cfg.WSReadLimitBytes != 4096 {
		t.Errorf("WSReadLimitBytes = %d, want 4096", cfg.WSReadLimitBytes)
	}
	if cfg.WSIdleTimeout != 30*time.Second {
		t.Errorf("WSIdleTimeout = %v, want 30s", cfg.WSIdleTimeout)
	}
	if cfg.MaxSessionsPerIP != 2 {
		t.Errorf("MaxSessionsPerIP = %d, want 2", cfg.MaxSessionsPerIP)
	}
	if cfg.MaxTotalSessions != 10 {
		t.Errorf("MaxTotalSessions = %d, want 10", cfg.MaxTotalSessions)
	}
	if cfg.ClientToken != "s3cret" {
		t.Errorf("ClientToken = %q, want s3cret", cfg.ClientToken)
	}
	if cfg.MetricsToken != "m3trics" {
		t.Errorf("MetricsToken = %q, want m3trics", cfg.MetricsToken)
	}
}

// An ALLOWED_ORIGINS value that parses to nothing must fail closed: no browser
// origin may be silently accepted because of a typo.
func TestEmptyAllowedOriginsFailsClosed(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", " , ")
	cfg := LoadConfig()
	for _, o := range cfg.AllowedOrigins {
		if o == "*" {
			t.Fatalf("empty ALLOWED_ORIGINS must not allow every origin, got %v", cfg.AllowedOrigins)
		}
	}
	if OriginAllowed(cfg.AllowedOrigins, "https://app.example.com") {
		t.Fatalf("empty ALLOWED_ORIGINS must reject unknown browser origins, got %v", cfg.AllowedOrigins)
	}
}
