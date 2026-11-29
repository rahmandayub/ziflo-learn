package config

import "testing"

// testKEK is a fixed, valid base64 32-byte KEK. It is a test constant, not a
// credential: it never protects real data.
const testKEK = "emlmbG8tdGVzdC1rZWstMzItYnl0ZXMtbG9uZyEhISE="

// prodEnv establishes a fully valid production configuration. Each test below
// breaks exactly one rule so the fail-closed refusal can be attributed to that
// rule alone. Env is restored automatically by t.Setenv.
func prodEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ZIFLO_ENV", "production")
	t.Setenv("ZIFLO_DATABASE_URL", "postgres://ziflo:ziflo@localhost:5432/ziflo?sslmode=disable")
	t.Setenv("ZIFLO_COOKIE_SECURE", "1")
	t.Setenv("ZIFLO_ALLOWED_ORIGINS", "https://app.example.com")
	t.Setenv("ZIFLO_ALLOW_NO_ORIGIN", "0")
	t.Setenv("ZIFLO_TRUSTED_PROXY_CIDR", "")
	t.Setenv("ZIFLO_KEY_ENCRYPTION_KEY", testKEK)
	// Pure BYOK: no platform key may exist outside dev.
	t.Setenv("GEMINI_API_KEY", "")
	// The legacy key is cleared so it cannot mask a missing ZIFLO_* value.
	t.Setenv("ALLOWED_ORIGINS", "")
}

func TestProductionRequiresDatabase(t *testing.T) {
	prodEnv(t)
	t.Setenv("ZIFLO_DATABASE_URL", "")
	if err := LoadConfig().Validate(); err == nil {
		t.Fatal("production without ZIFLO_DATABASE_URL must refuse startup")
	}
}

func TestProductionRequiresCookieSecure(t *testing.T) {
	for _, bad := range []string{"", "0", "true", "yes"} {
		t.Run("value="+bad, func(t *testing.T) {
			prodEnv(t)
			t.Setenv("ZIFLO_COOKIE_SECURE", bad)
			if err := LoadConfig().Validate(); err == nil {
				t.Fatalf("production with ZIFLO_COOKIE_SECURE=%q must refuse startup", bad)
			}
		})
	}
}

func TestProductionRequiresAllowedOrigins(t *testing.T) {
	t.Run("empty canonical", func(t *testing.T) {
		prodEnv(t)
		t.Setenv("ZIFLO_ALLOWED_ORIGINS", "")
		if err := LoadConfig().Validate(); err == nil {
			t.Fatal("production with empty ZIFLO_ALLOWED_ORIGINS must refuse startup")
		}
	})
	t.Run("legacy only rejected", func(t *testing.T) {
		prodEnv(t)
		t.Setenv("ZIFLO_ALLOWED_ORIGINS", "")
		t.Setenv("ALLOWED_ORIGINS", "https://example.com")
		if err := LoadConfig().Validate(); err == nil {
			t.Fatal("production with only legacy ALLOWED_ORIGINS must refuse startup")
		}
	})
	t.Run("canonical accepted", func(t *testing.T) {
		prodEnv(t)
		t.Setenv("ZIFLO_ALLOWED_ORIGINS", "https://example.com")
		t.Setenv("ALLOWED_ORIGINS", "")
		if err := LoadConfig().Validate(); err != nil {
			t.Fatalf("production with ZIFLO_ALLOWED_ORIGINS must start: %v", err)
		}
	})
}

// The legacy variable remains a dev-only fallback for backward compatibility.
func TestDevLegacyOriginsFallback(t *testing.T) {
	t.Setenv("ZIFLO_ENV", "dev")
	t.Setenv("ZIFLO_ALLOWED_ORIGINS", "")
	t.Setenv("ALLOWED_ORIGINS", "https://legacy.example.com")
	cfg := LoadConfig()
	if !OriginAllowed(cfg.AllowedOrigins, "https://legacy.example.com") {
		t.Fatalf("dev legacy origins not applied: %v", cfg.AllowedOrigins)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("dev must accept the legacy origins fallback: %v", err)
	}
}

func TestProductionRefusesAllowNoOrigin(t *testing.T) {
	prodEnv(t)
	t.Setenv("ZIFLO_ALLOW_NO_ORIGIN", "1")
	if err := LoadConfig().Validate(); err == nil {
		t.Fatal("production with ZIFLO_ALLOW_NO_ORIGIN=1 must refuse startup")
	}
}

func TestUnparsableTrustedProxyCIDRHalts(t *testing.T) {
	prodEnv(t)
	t.Setenv("ZIFLO_TRUSTED_PROXY_CIDR", "not-a-cidr/999")
	if err := LoadConfig().Validate(); err == nil {
		t.Fatal("unparsable ZIFLO_TRUSTED_PROXY_CIDR must halt startup")
	}
}

// The four production gates above must not block local development, where an
// in-memory/absent DB and a permissive origin are expected.
func TestDevModeSkipsProductionGates(t *testing.T) {
	t.Setenv("ZIFLO_ENV", "dev")
	t.Setenv("ZIFLO_DATABASE_URL", "")
	t.Setenv("ZIFLO_COOKIE_SECURE", "")
	t.Setenv("ZIFLO_ALLOW_NO_ORIGIN", "1")
	t.Setenv("ZIFLO_ALLOWED_ORIGINS", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("ZIFLO_TRUSTED_PROXY_CIDR", "")
	if err := LoadConfig().Validate(); err != nil {
		t.Fatalf("dev mode must skip production gates: %v", err)
	}
}

func TestValidProductionConfigPasses(t *testing.T) {
	prodEnv(t)
	if err := LoadConfig().Validate(); err != nil {
		t.Fatalf("a fully configured production env must pass: %v", err)
	}
}

// ZIFLO_ENV has no default: unset or any value other than "dev" is production.
func TestUnsetEnvIsProduction(t *testing.T) {
	prodEnv(t)
	t.Setenv("ZIFLO_ENV", "")
	t.Setenv("ZIFLO_DATABASE_URL", "")
	if err := LoadConfig().Validate(); err == nil {
		t.Fatal("unset ZIFLO_ENV must be treated as production")
	}
}

// Pure BYOK: a deployed instance must never carry a platform key.
func TestProductionRefusesPlatformGeminiKey(t *testing.T) {
	prodEnv(t)
	t.Setenv("GEMINI_API_KEY", "test-platform-key-not-a-credential")
	if err := LoadConfig().Validate(); err == nil {
		t.Fatal("production with GEMINI_API_KEY set must refuse startup (pure BYOK)")
	}
}

// Per-user keys cannot be sealed without a KEK, so a deploy without one is
// unusable: refuse at startup rather than fail every decrypt at runtime.
func TestProductionRequiresKeyEncryptionKey(t *testing.T) {
	prodEnv(t)
	t.Setenv("ZIFLO_KEY_ENCRYPTION_KEY", "")
	if err := LoadConfig().Validate(); err == nil {
		t.Fatal("production without ZIFLO_KEY_ENCRYPTION_KEY must refuse startup")
	}
}

// Dev keeps the platform key as a convenience, so the BYOK gate must not
// make local development impossible.
func TestDevAllowsPlatformKey(t *testing.T) {
	t.Setenv("ZIFLO_ENV", "dev")
	t.Setenv("GEMINI_API_KEY", "test-platform-key-not-a-credential")
	t.Setenv("ZIFLO_KEY_ENCRYPTION_KEY", "")
	if err := LoadConfig().Validate(); err != nil {
		t.Fatalf("dev must accept a platform key: %v", err)
	}
}
