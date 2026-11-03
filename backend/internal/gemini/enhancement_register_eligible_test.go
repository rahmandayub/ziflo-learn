package gemini

import "testing"

func TestRegisterEligibleTrigger(t *testing.T) {
	// correct always dispatches
	if !ShouldEnhanceWithText(EnhancementRegisterEligible, "correct", "There are many people here.") {
		t.Errorf("register-eligible should dispatch correct")
	}
	// corrected never dispatches under register-eligible (same as mismatch)
	if ShouldEnhanceWithText(EnhancementRegisterEligible, "corrected", "Yesterday I go to the market.") {
		t.Errorf("register-eligible must not dispatch corrected")
	}
	// not_applicable full utterances dispatch
	if !ShouldEnhanceWithText(EnhancementRegisterEligible, "not_applicable", "I need your help now.") {
		t.Errorf("register-eligible should dispatch not_applicable full utterance")
	}
	if !ShouldEnhanceWithText(EnhancementRegisterEligible, "not_applicable", "Please sit down and tell me your name.") {
		t.Errorf("register-eligible should dispatch U03 full utterance")
	}
	// fillers/backchannels do not dispatch
	for _, filler := range []string{"mornings", "not really", "yes please", "What?", "yeah me too"} {
		if ShouldEnhanceWithText(EnhancementRegisterEligible, "not_applicable", filler) {
			t.Errorf("register-eligible must not dispatch filler %q", filler)
		}
	}
	// legacy ShouldEnhance (no text) preserves shipped behavior: not_applicable never dispatches
	for _, trig := range []EnhancementTrigger{EnhancementMismatch, EnhancementAlways, EnhancementCorrectedOrCorrect, EnhancementRegisterEligible} {
		if ShouldEnhance(trig, "not_applicable") {
			t.Errorf("ShouldEnhance(%q, not_applicable) must be false (shipped gate)", trig)
		}
	}
	// IsFullUtterance heuristic
	if !IsFullUtterance("I need your help now.") {
		t.Errorf("IsFullUtterance should be true for full sentence")
	}
	if IsFullUtterance("mornings") || IsFullUtterance("What?") {
		t.Errorf("IsFullUtterance should be false for fragments")
	}
}

func TestIsFallbackScenario(t *testing.T) {
	if IsFallbackScenario("casual chat with a friend", "casual") {
		t.Errorf("friend should not be fallback")
	}
	if IsFallbackScenario("email to a boss", "formal") {
		t.Errorf("boss should not be fallback")
	}
	if !IsFallbackScenario("discussing quantum computing on Mars", "conversational") {
		t.Errorf("novel topic should be fallback")
	}
	if !IsFallbackScenario("discussing bossa nova", "") {
		t.Errorf("bossa nova should be fallback (not boss)")
	}
	if IsFallbackScenario("friendly customer service feedback", "") {
		t.Errorf("friendly customer service should hit customer-service bucket, not fallback")
	}
}
