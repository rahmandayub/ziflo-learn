package gemini

// Tests for the non-blocking enhancement layer: trigger policy, payload
// parsing, and the schema split that keeps the correction call fast.

import (
	"context"
	"strings"
	"testing"
)

func TestShouldEnhanceMismatchIsTheDefault(t *testing.T) {
	// Default policy: enhance clean turns only. A corrected turn already has
	// the learner's attention, and a help request needs scaffolding, not a
	// style critique.
	cases := []struct {
		status string
		want   bool
	}{
		{"correct", true},
		{"corrected", false},
		{"not_applicable", false},
		{"", false},
	}
	for _, c := range cases {
		if got := ShouldEnhance(DefaultEnhancementTrigger, c.status); got != c.want {
			t.Errorf("status=%q: ShouldEnhance = %v, want %v", c.status, got, c.want)
		}
	}
}

func TestShouldEnhanceAlwaysAndOff(t *testing.T) {
	for _, status := range []string{"correct", "corrected", ""} {
		if !ShouldEnhance(EnhancementAlways, status) {
			t.Errorf("always: status=%q should enhance", status)
		}
		if ShouldEnhance(EnhancementOff, status) {
			t.Errorf("off: status=%q must not enhance", status)
		}
	}
	// A help request is never enhanced, whatever the trigger says. Critiquing
	// "I'm stuck" is not a configuration anyone should be able to select.
	for _, trigger := range []EnhancementTrigger{EnhancementAlways, EnhancementMismatch, EnhancementOff} {
		if ShouldEnhance(trigger, "not_applicable") {
			t.Errorf("trigger=%q: a help request must never be enhanced", trigger)
		}
	}
}

func TestShouldEnhanceCorrectedOrCorrect(t *testing.T) {
	cases := []struct {
		status string
		want   bool
	}{
		{"correct", true},
		{"corrected", true},
		{"not_applicable", false},
		{"", false},
	}
	for _, c := range cases {
		if got := ShouldEnhance(EnhancementCorrectedOrCorrect, c.status); got != c.want {
			t.Errorf("status=%q: ShouldEnhance = %v, want %v", c.status, got, c.want)
		}
	}
}

func TestParseEnhancementTriggerFallsBackSafely(t *testing.T) {
	// An unknown value must never silently become "always": that would double
	// the per-turn cost from a typo.
	cases := map[string]EnhancementTrigger{
		"":                     DefaultEnhancementTrigger,
		"  ALWAYS  ":           EnhancementAlways,
		"corrected-or-correct": EnhancementCorrectedOrCorrect,
		"off":                  EnhancementOff,
		"mismatch":             EnhancementMismatch,
		"bogus":                DefaultEnhancementTrigger,
		"yes":                  DefaultEnhancementTrigger,
	}
	for in, want := range cases {
		if got := ParseEnhancementTrigger(in); got != want {
			t.Errorf("ParseEnhancementTrigger(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseEnhancementArgsDropsMalformedAlternatives(t *testing.T) {
	args := jsonArgs(`{
		"naturalness": {"score": 3, "assessment": "slightly_stiff", "issue": "Blunt."},
		"register": {"detected": "blunt", "expected": "polite", "match": false},
		"alternatives": [
			{"register": "polite", "text": "Could I see the menu, please?", "when_to_use": "At a restaurant.", "why_better": "Softer."},
			{"register": "polite"},
			{"text": "No register here."},
			{"register": "unknown_register", "text": "Still accepted structurally."},
			"not an object"
		]
	}`)
	e := ParseEnhancementArgs(args)
	if e == nil {
		t.Fatal("expected a parsed enhancement")
	}
	if len(e.Alternatives) != 2 {
		t.Fatalf("alternatives = %d, want 2 (missing text and missing register are dropped)", len(e.Alternatives))
	}
	if e.Alternatives[0].Register != "polite" || e.Alternatives[0].Text == "" {
		t.Errorf("first alternative parsed wrong: %+v", e.Alternatives[0])
	}
	if e.NaturalnessScore != 3 {
		t.Errorf("naturalness score = %v, want 3", e.NaturalnessScore)
	}
	if e.RegisterMatch {
		t.Error("register match = true, want false")
	}
}

func TestParseEnhancementArgsReturnsNilWhenNothingActionable(t *testing.T) {
	// Natural sentence, no alternatives, no praise: sending this would make
	// the UI render an empty card, so it must be nil.
	args := jsonArgs(`{
		"naturalness": {"score": 5, "assessment": "natural"},
		"register": {"detected": "neutral", "expected": "neutral", "match": true},
		"alternatives": []
	}`)
	if e := ParseEnhancementArgs(args); e != nil {
		t.Errorf("expected nil for a fully natural turn, got %+v", e)
	}
}

func TestParseEnhancementArgsKeepsPraiseEvenWithoutAlternatives(t *testing.T) {
	args := jsonArgs(`{
		"naturalness": {"score": 5, "assessment": "natural"},
		"register": {"detected": "neutral", "expected": "neutral", "match": true},
		"praise": "That sounded completely natural."
	}`)
	e := ParseEnhancementArgs(args)
	if e == nil {
		t.Fatal("praise alone is actionable and must survive")
	}
	if e.Praise == "" {
		t.Error("praise was dropped")
	}
}

func TestParseEnhancementArgsEmptyIsNil(t *testing.T) {
	if e := ParseEnhancementArgs(nil); e != nil {
		t.Error("nil args must yield nil")
	}
	if e := ParseEnhancementArgs(map[string]any{}); e != nil {
		t.Error("empty args must yield nil")
	}
}

// The whole reason the enhancement is a second call: the correction schema
// must stay small. If the two schemas ever merge again, the correction starts
// paying for the enhancement, which is the regression this design prevents.
func TestEnhancementSchemaIsSeparateFromCorrectionSchema(t *testing.T) {
	c := &Client{}
	correction := c.buildTools()
	enhancement := buildEnhancementTools()

	if len(correction) != 1 || len(enhancement) != 1 {
		t.Fatalf("expected one declaration each, got %d and %d", len(correction), len(enhancement))
	}
	corrName := correction[0].FunctionDeclarations[0].Name
	enhName := enhancement[0].FunctionDeclarations[0].Name
	if corrName == enhName {
		t.Fatalf("the two passes share a tool name %q; they must be distinct", corrName)
	}
	// The correction declaration must not carry the enhancement fields.
	corrProps := correction[0].FunctionDeclarations[0].Parameters.Properties
	for _, forbidden := range []string{"alternatives", "naturalness", "register"} {
		if _, ok := corrProps[forbidden]; ok {
			t.Errorf("correction schema contains enhancement field %q; the split has regressed", forbidden)
		}
	}
	// And the enhancement declaration must not carry correction fields.
	enhProps := enhancement[0].FunctionDeclarations[0].Parameters.Properties
	for _, forbidden := range []string{"errors", "corrected_full", "suggestions"} {
		if _, ok := enhProps[forbidden]; ok {
			t.Errorf("enhancement schema contains correction field %q; the split has regressed", forbidden)
		}
	}
}

func TestAnalyzeEnhancementIsInertOnV1(t *testing.T) {
	// The v1 default must not open a second socket, even by accident.
	c := &Client{model: "models/gemini-3.8-live"}
	res := c.AnalyzeEnhancement(context.Background(), EnhancementRequest{Text: "Give me the menu."})
	if res.Err == nil {
		t.Fatal("expected an error on the v1 profile")
	}
	if res.Err != ErrEnhancementDisabled {
		t.Errorf("err = %v, want ErrEnhancementDisabled", res.Err)
	}
	if res.Enhancement != nil {
		t.Error("v1 must never produce an enhancement")
	}
}

func TestAnalyzeEnhancementRejectsEmptyText(t *testing.T) {
	c := &Client{model: "models/gemini-3.8-live"}
	c.SetFeedbackProfile(FeedbackProfileV2)
	res := c.AnalyzeEnhancement(context.Background(), EnhancementRequest{Text: "   "})
	if res.Err == nil {
		t.Fatal("empty text must not start a call")
	}
}

func TestBuildEnhancementPromptNamesBothAxes(t *testing.T) {
	p := BuildEnhancementPrompt("ordering at a restaurant", "Intermediate")
	for _, want := range []string{"naturalness", "register", "report_enhancement", "ordering at a restaurant", "Intermediate"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	// It must not ask for grammar errors: that is the other pass.
	if !strings.Contains(p, "Never report grammar errors") {
		t.Error("prompt does not fence off the correction pass")
	}
}

func TestAnalyzeEnhancementRefusesHelpRequests(t *testing.T) {
	// Measured before this guard: "What?" in a customer-service scenario came
	// back with two register alternatives. The dispatch policy already skips
	// these turns; the analyzer refuses them too, so a direct caller cannot
	// produce a style critique of a request for help.
	c := &Client{model: "models/gemini-3.8-live"}
	c.SetFeedbackProfile(FeedbackProfileV2)
	res := c.AnalyzeEnhancement(context.Background(), EnhancementRequest{
		Text: "What?", CorrectionStatus: "not_applicable",
	})
	if res.Err == nil {
		t.Fatal("a help request must not be analysed for style")
	}
	if res.Enhancement != nil {
		t.Error("a help request must not produce alternatives")
	}
}

func TestBuildEnhancementPromptThreadsFormality(t *testing.T) {
	withFormality := BuildEnhancementPrompt("ordering at a restaurant", "Intermediate", "polite")
	if !strings.Contains(withFormality, "Situation formality: polite") {
		t.Fatalf("formality missing from L2 prompt: %q", withFormality)
	}
	if !strings.Contains(withFormality, "register.match against this formality") {
		t.Fatal("formality must be tied to the register judgement")
	}
	// Callers that pass no formality keep the previous prompt exactly.
	withoutFormality := BuildEnhancementPrompt("ordering at a restaurant", "Intermediate")
	if strings.Contains(withoutFormality, "Situation formality") {
		t.Fatal("empty formality must not add a line")
	}
}

func TestDefaultFormalityMatchesRegisterBuckets(t *testing.T) {
	cases := map[string]string{
		"casual chat with a friend":    "casual",
		"meeting with a team":          "neutral",
		"ordering at a restaurant":     "polite",
		"job interview":                "formal",
		"email to a boss":              "formal",
		"customer service call":        "polite",
		"asking a stranger directions": "polite",
		"my favorite hiking trails":    "",
		"":                             "",
	}
	for scenario, want := range cases {
		if got := DefaultFormality(scenario); got != want {
			t.Errorf("DefaultFormality(%q) = %q, want %q", scenario, got, want)
		}
	}
}

func TestV2SetupAddsDerivedFormalityToLayer1(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	client.feedbackProfile = FeedbackProfileV2
	setup := client.buildSetupMessage("English", "Intermediate", "", "Kai", "", "ordering at a restaurant")
	text := setup.Setup.SystemInstruction.Parts[0].Text
	if !strings.Contains(text, "Situation formality: polite") {
		t.Fatal("v2 layer-1 prompt must carry the derived formality")
	}
	// A free-text topic resolves to no bucket; do not invent one.
	other := client.buildSetupMessage("English", "Intermediate", "", "Kai", "", "my favorite hiking trails")
	if strings.Contains(other.Setup.SystemInstruction.Parts[0].Text, "Situation formality") {
		t.Fatal("free-text topic must not claim a derived formality")
	}
}
