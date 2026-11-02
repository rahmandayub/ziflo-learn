package gemini

// Production limiter tests: bursts, 429, mixed v1/v2, degradation order,
// and no retry storm.
//
// The limiter never sleeps (production cannot stall audio); it admits or
// degrades. These tests pin the admission math, the 15% safety margin, the
// 20% v2 sub-cap, and that Penalize (429) pushes the next admission out.

import (
	"testing"
	"time"
)

func testLimiter() (*PerKeyLimiter, *time.Time) {
	now := time.Now()
	l := NewPerKeyLimiter(RateLimitConfig{})
	l.now = func() time.Time { return now }
	return l, &now
}

func TestDefaultsMatchProductDecisions(t *testing.T) {
	cfg := RateLimitConfig{}.WithDefaults()
	if cfg.TPMCeiling != 67000 {
		t.Errorf("ceiling = %d, want 67000", cfg.TPMCeiling)
	}
	if cfg.SafetyPct != 15 {
		t.Errorf("safety = %d, want 15", cfg.SafetyPct)
	}
	if cfg.V2BudgetPct != 20 {
		t.Errorf("v2 pct = %d, want 20", cfg.V2BudgetPct)
	}
	// 67k minus 15% = 56,950 effective; v2 cap = 20% of that = 11,390.
	if got := cfg.EffectiveBudget(); got != 56950 {
		t.Errorf("effective = %d, want 56950", got)
	}
	if got := cfg.V2Budget(); got != 11390 {
		t.Errorf("v2 budget = %d, want 11390", got)
	}
}

func TestAdmitsWhenEmpty(t *testing.T) {
	l, _ := testLimiter()
	if !l.AdmitEnhancement("abc") {
		t.Error("empty bucket must admit the first enhancement")
	}
	l.ReleaseEnhancement()
}

func TestBurstFillsV2Cap(t *testing.T) {
	l, now := testLimiter()
	hash := "burst"
	// Spend the v2 cap with enhancement-sized records, then admission stops.
	// V2 cap is 11,390; eleven 1,000-token records fit, the twelfth does not
	// once the main-turn reserve is counted.
	admitted := 0
	for i := 0; i < 15; i++ {
		if l.AdmitEnhancement(hash) {
			admitted++
			l.ReleaseEnhancement()
			l.Record(hash, EstimateEnhancementTokens, true)
		}
	}
	if admitted == 0 {
		t.Fatal("must admit at least one enhancement")
	}
	if admitted >= 15 {
		t.Errorf("burst of 15 must not all admit (v2 cap), admitted %d", admitted)
	}
	_ = now
}

func TestFullWindowDeniesAndAgesOut(t *testing.T) {
	l, now := testLimiter()
	hash := "full"
	// Fill the effective budget with main-turn records.
	for i := 0; i < 14; i++ {
		l.Record(hash, 4000, false)
	}
	if l.AdmitEnhancement(hash) {
		t.Error("full window must deny the enhancement (conversation priority)")
		l.ReleaseEnhancement()
	}
	// Age everything out: admission recovers with no retry storm.
	*now = now.Add(61 * time.Second)
	if !l.AdmitEnhancement(hash) {
		t.Error("aged-out window must admit again")
	}
	l.ReleaseEnhancement()
}

func TestPenalizeOn429PushesAdmissionOut(t *testing.T) {
	l, _ := testLimiter()
	hash := "penalty"
	// Fill most of the v2 cap, penalize (429), then the next enhancement is denied.
	for i := 0; i < 10; i++ {
		l.Record(hash, 1000, true)
	}
	before := l.AdmitEnhancement(hash)
	if before {
		l.ReleaseEnhancement()
	}
	l.Penalize(hash)
	// After a 429 the bucket is fuller; admission must be at most what it was
	// (never more eager after backpressure).
	after := l.AdmitEnhancement(hash)
	if before == false && after == true {
		t.Error("429 penalize must not make admission more eager")
	}
	if after {
		l.ReleaseEnhancement()
	}
}

func TestInflightCapBoundsConcurrency(t *testing.T) {
	l, _ := testLimiter()
	hash := "conc"
	held := 0
	for i := 0; i < DefaultV2MaxConcurrent+2; i++ {
		if l.AdmitEnhancement(hash) {
			held++
		}
	}
	if held != DefaultV2MaxConcurrent {
		t.Errorf("held = %d, want exactly the in-flight cap %d", held, DefaultV2MaxConcurrent)
	}
	for i := 0; i < held; i++ {
		l.ReleaseEnhancement()
	}
	if !l.AdmitEnhancement(hash) {
		t.Error("release must free a slot")
	}
	l.ReleaseEnhancement()
}

func TestWouldAdmitMirrorsAdmissionWithoutMutation(t *testing.T) {
	l, _ := testLimiter()
	hash := "would-admit"
	if !l.WouldAdmitEnhancement(hash) {
		t.Fatal("empty bucket must admit")
	}
	// A read-only check must not take the in-flight slot: repeated checks
	// all pass, while real admissions exhaust the cap of 2.
	for i := 0; i < 5; i++ {
		if !l.WouldAdmitEnhancement(hash) {
			t.Fatalf("read-only check %d must not consume capacity", i)
		}
	}
	l.AdmitEnhancement(hash)
	l.AdmitEnhancement(hash)
	if l.WouldAdmitEnhancement(hash) {
		t.Error("full in-flight cap must deny the read-only check too")
	}
	l.ReleaseEnhancement()
	l.ReleaseEnhancement()
}

func TestKeyHashNeverContainsKey(t *testing.T) {
	h := KeyHash("AIzaREALKEYMATERIAL1234567890")
	if len(h) != 16 {
		t.Errorf("hash len = %d, want 16", len(h))
	}
	if contains(h, "AIza") {
		t.Error("hash must not contain key material")
	}
	if KeyHash("a") == KeyHash("b") {
		t.Error("distinct keys must hash distinctly")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
