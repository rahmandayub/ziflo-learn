package gemini

import "testing"

func TestTierForcesV1WhenCeilingLow(t *testing.T) {
	force, reason := ShouldForceV1ForTier(10000, "models/gemini-3.8-live")
	if !force || reason != TierLowTPM {
		t.Errorf("low ceiling must force v1, got force=%v reason=%q", force, reason)
	}
}

func TestTierAllowsDefaultCeiling(t *testing.T) {
	force, _ := ShouldForceV1ForTier(67000, "models/gemini-3.8-live")
	if force {
		t.Error("default ceiling must not force v1")
	}
}

func TestTierForcesV1OnBadModel(t *testing.T) {
	force, _ := ShouldForceV1ForTier(67000, "")
	if force {
		t.Error("empty model (unset, defaults apply) must not force v1")
	}
	force, reason := ShouldForceV1ForTier(67000, "models/unsupported-xyz")
	if !force || reason != TierModelInaccessible {
		t.Errorf("unsupported model must force v1, got %v %q", force, reason)
	}
}
