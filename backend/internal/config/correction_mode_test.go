// backend/internal/config/correction_mode_test.go
package config

import (
	"os"
	"testing"
)

// The correction path is selected by ZIFLO_CORRECTION_MODE. The default must
// stay the measured, shipping behaviour: an unset or mistyped value can never
// silently enable an experimental path.
func TestCorrectionModeDefaultsToBlocking(t *testing.T) {
	for _, value := range []string{"", "  ", "nonsense", "NON-BLOCKING", "async"} {
		t.Setenv("ZIFLO_CORRECTION_MODE", value)
		if got := correctionMode(); got != CorrectionModeBlocking {
			t.Errorf("ZIFLO_CORRECTION_MODE=%q must fall back to blocking, got %q", value, got)
		}
	}
}

func TestCorrectionModeAcceptsKnownValues(t *testing.T) {
	cases := map[string]string{
		"blocking":    CorrectionModeBlocking,
		"nonblocking": CorrectionModeNonBlocking,
		"NONBLOCKING": CorrectionModeNonBlocking,
		// The sidecar path was removed by product constraint (single model
		// only): the value must fall back to blocking, never resurrect it.
		"sidecar": CorrectionModeBlocking,
	}
	for value, want := range cases {
		t.Setenv("ZIFLO_CORRECTION_MODE", value)
		if got := correctionMode(); got != want {
			t.Errorf("ZIFLO_CORRECTION_MODE=%q => %q, want %q", value, got, want)
		}
	}
}

// The mode must reach the client, or the flag would be decorative.
func TestCorrectionModeIsWiredIntoConfig(t *testing.T) {
	t.Setenv("ZIFLO_CORRECTION_MODE", "nonblocking")
	os.Unsetenv("PORT")
	cfg := LoadConfig()
	if cfg.CorrectionMode != CorrectionModeNonBlocking {
		t.Fatalf("LoadConfig must carry the correction mode, got %q", cfg.CorrectionMode)
	}
}
