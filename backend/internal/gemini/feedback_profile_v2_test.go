package gemini

import (
	"strings"
	"testing"
)

// The v2 profile is opt-in. These tests pin both halves of that contract:
// the default stays byte-identical to v1, and v2 adds the enhancement layer
// without dropping any v1 field.

func TestFeedbackProfileDefaultsToV1(t *testing.T) {
	// No profile set, or an unrecognised one, must resolve to v1.
	for _, v := range []string{"", "v1", "V1", "2", "v3", "garbage"} {
		c := &Client{model: CanonicalModel}
		c.SetFeedbackProfile(v)
		if got := c.profileFor(); got != "" {
			t.Errorf("profile %q must resolve to v1 (empty), got %q", v, got)
		}
	}

	c := &Client{model: CanonicalModel}
	c.SetFeedbackProfile(" V2 ")
	if got := c.profileFor(); got != FeedbackProfileV2 {
		t.Errorf("case/space-insensitive v2 must resolve to v2, got %q", got)
	}
}

func TestV1SetupHasNoEnhancementFields(t *testing.T) {
	c := &Client{model: CanonicalModel}
	setup := c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	params := setup.Setup.Tools[0].FunctionDeclarations[0].Parameters
	for _, forbidden := range []string{"alternatives", "naturalness", "register", "priority_item", "praise"} {
		if _, ok := params.Properties[forbidden]; ok {
			t.Errorf("v1 must not declare %q", forbidden)
		}
	}
	if _, ok := params.Properties["errors"]; !ok {
		t.Error("v1 must still declare errors")
	}
	inst := setup.Setup.SystemInstruction.Parts[0].Text
	if strings.Contains(inst, "LAYER 2") {
		t.Error("v1 prompt must not contain the v2 enhancement rules")
	}
	if !strings.Contains(inst, "Pedagogical Tool Rules (English Learning MVP)") {
		t.Error("v1 prompt must keep the original rules block")
	}
}

func TestV2SetupCorrectionOnlyAndKeepsV1Fields(t *testing.T) {
	c := &Client{model: CanonicalModel}
	c.SetFeedbackProfile("v2")
	setup := c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	params := setup.Setup.Tools[0].FunctionDeclarations[0].Parameters

	// Layer 2 enhancement fields must NOT be in Layer 1 (keeps correction fast).
	for _, forbidden := range []string{"naturalness", "register", "alternatives"} {
		if _, ok := params.Properties[forbidden]; ok {
			t.Errorf("v2 Layer 1 must NOT declare %q (enhancement belongs in Layer 2)", forbidden)
		}
	}
	// Layer 1 correction fields preserved.
	for _, want := range []string{"status", "original", "corrected_full", "errors", "suggestions", "priority_item"} {
		if _, ok := params.Properties[want]; !ok {
			t.Errorf("v2 Layer 1 must declare %q", want)
		}
	}

	// Error items gained severity and category.
	errItem := params.Properties["errors"].Items
	if _, ok := errItem.Properties["severity"]; !ok {
		t.Error("v2 error items must declare severity")
	}
	if _, ok := errItem.Properties["category"]; !ok {
		t.Error("v2 error items must keep the category")
	}

	inst := setup.Setup.SystemInstruction.Parts[0].Text
	// Layer 2 rules must not be in Layer 1 prompt.
	if strings.Contains(inst, "LAYER 2 — ENHANCEMENT") {
		t.Error("v2 Layer 1 prompt must not carry Layer 2 enhancement rules")
	}
	if !strings.Contains(inst, "DO NOT FLAG") {
		t.Error("v2 prompt must carry the anti-over-correction rules")
	}
	if !strings.Contains(inst, "INDONESIAN L1 INTERFERENCE") {
		t.Error("v2 prompt must carry L1 guidance")
	}
	// The v1 block must be replaced, not duplicated.
	if strings.Contains(inst, "Pedagogical Tool Rules (English Learning MVP)") {
		t.Error("v2 must replace the v1 rules block, not append to it")
	}
}

func TestV2KeepsNonBlockingContract(t *testing.T) {
	c := &Client{model: CanonicalModel, correctionMode: "nonblocking"}
	c.SetFeedbackProfile("v2")
	setup := c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	decl := setup.Setup.Tools[0].FunctionDeclarations[0]
	if decl.Behavior != FunctionBehaviorNonBlocking {
		t.Errorf("v2 must preserve the nonblocking behavior, got %q", decl.Behavior)
	}
	if !strings.Contains(setup.Setup.SystemInstruction.Parts[0].Text, "Speak-first rule") {
		t.Error("v2 must preserve the speak-first rule under nonblocking")
	}
}
