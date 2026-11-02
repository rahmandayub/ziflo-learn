package gemini

// Tests for the deterministic enhancement validator.
//
// The rule that matters most: a detected register mismatch with no alternative
// is a failure, not a pass. That was 2 of 17 cases in the earlier v2 run, and
// it is the worst failure mode -- it tells the learner something is wrong and
// gives them nothing to do about it.

import (
	"strings"
	"testing"

	"ziflo/backend/internal/obs"
)

func alt(register, text string) EnhancementAlternative {
	return EnhancementAlternative{
		Register:  register,
		Text:      text,
		WhenToUse: "When talking to a stranger.",
		WhyBetter: "Adds a softener.",
	}
}

func TestValidatorAcceptsAWellFormedMismatch(t *testing.T) {
	e := &Enhancement{
		NaturalnessScore: 3,
		DetectedRegister: "blunt",
		ExpectedRegister: "polite",
		RegisterMatch:    false,
		Alternatives:     []EnhancementAlternative{alt("polite", "Could I see the menu, please?")},
	}
	if v := ValidateEnhancement(e, "Give me the menu.", "correct"); v != nil {
		t.Errorf("unexpected violation: %v", v.Rule)
	}
}

func TestValidatorRejectsMismatchWithoutAlternative(t *testing.T) {
	// The exact failure from the earlier run.
	e := &Enhancement{
		NaturalnessScore: 3,
		DetectedRegister: "blunt",
		ExpectedRegister: "polite",
		RegisterMatch:    false,
		Alternatives:     nil,
	}
	v := ValidateEnhancement(e, "Give me the menu.", "correct")
	if v == nil {
		t.Fatal("a mismatch with no alternative must be rejected")
	}
	if v.Rule != RuleMismatchNeedsAlternative {
		t.Errorf("rule = %q, want %q", v.Rule, RuleMismatchNeedsAlternative)
	}
	// The repair must quote the rule and name the expected register.
	if !strings.Contains(v.Instruction, "polite") {
		t.Error("repair instruction should name the expected register")
	}
}

func TestValidatorRejectsStiffCleanSentenceWithoutAlternative(t *testing.T) {
	e := &Enhancement{
		NaturalnessScore: 2,
		RegisterMatch:    true,
		Alternatives:     nil,
	}
	v := ValidateEnhancement(e, "I am waiting for your answer.", "correct")
	if v == nil || v.Rule != RuleStiffNeedsAlternative {
		t.Fatalf("expected %q, got %v", RuleStiffNeedsAlternative, v)
	}
}

func TestValidatorAllowsStiffScoreWhenTheTurnWasCorrected(t *testing.T) {
	// A corrected turn is already being rewritten by layer 1; a second
	// obligation to supply an alternative would double the message.
	e := &Enhancement{
		NaturalnessScore: 2,
		RegisterMatch:    true,
		Alternatives:     nil,
	}
	if v := ValidateEnhancement(e, "I go to market.", "corrected"); v != nil {
		t.Errorf("a corrected turn should not be forced to add alternatives: %v", v.Rule)
	}
}

func TestValidatorRejectsTooManyAlternatives(t *testing.T) {
	e := &Enhancement{
		RegisterMatch: true,
		Alternatives: []EnhancementAlternative{
			alt("casual", "Can I see the menu?"),
			alt("polite", "Could I see the menu, please?"),
			alt("formal", "May I please see the menu?"),
		},
	}
	v := ValidateEnhancement(e, "Give me the menu.", "correct")
	if v == nil || v.Rule != RuleTooManyAlternatives {
		t.Fatalf("expected %q, got %v", RuleTooManyAlternatives, v)
	}
}

func TestValidatorRejectsIncompleteAlternative(t *testing.T) {
	// Missing why_better: the learner is told a wording is better but not why.
	e := &Enhancement{
		RegisterMatch: false,
		Alternatives: []EnhancementAlternative{{
			Register:  "polite",
			Text:      "Could I see the menu, please?",
			WhenToUse: "At a restaurant.",
			// WhyBetter deliberately empty.
		}},
	}
	v := ValidateEnhancement(e, "Give me the menu.", "correct")
	if v == nil || v.Rule != RuleAlternativeIncomplete {
		t.Fatalf("expected %q, got %v", RuleAlternativeIncomplete, v)
	}
}

func TestValidatorRejectsAlternativeEqualToOriginal(t *testing.T) {
	e := &Enhancement{
		RegisterMatch: true,
		Alternatives: []EnhancementAlternative{
			alt("polite", "Give me the menu."), // identical, modulo punctuation
		},
	}
	v := ValidateEnhancement(e, "Give me the menu.", "correct")
	if v == nil || v.Rule != RuleAlternativeIsOriginal {
		t.Fatalf("expected %q, got %v", RuleAlternativeIsOriginal, v)
	}
}

func TestValidatorRejectsTwoAlternativesInTheSameRegister(t *testing.T) {
	e := &Enhancement{
		RegisterMatch: true,
		Alternatives: []EnhancementAlternative{
			alt("polite", "Could I see the menu, please?"),
			alt("polite", "May I have the menu, please?"),
		},
	}
	v := ValidateEnhancement(e, "Give me the menu.", "correct")
	if v == nil || v.Rule != RuleAlternativesRepeat {
		t.Fatalf("expected %q, got %v", RuleAlternativesRepeat, v)
	}
}

func TestValidatorAcceptsNaturalTurnWithNoAlternatives(t *testing.T) {
	e := &Enhancement{
		NaturalnessScore: 5,
		RegisterMatch:    true,
		Alternatives:     nil,
		Praise:           "That sounded completely natural.",
	}
	if v := ValidateEnhancement(e, "I had a lovely time, thank you.", "correct"); v != nil {
		t.Errorf("a natural turn needs no alternative: %v", v.Rule)
	}
}

func TestValidatorIgnoresNilPayload(t *testing.T) {
	if v := ValidateEnhancement(nil, "anything", "correct"); v != nil {
		t.Error("nil payload must not be a violation")
	}
}

func TestValidatorRejectsRegisterMatchInconsistent(t *testing.T) {
	e := &Enhancement{
		DetectedRegister: "casual",
		ExpectedRegister: "neutral",
		RegisterMatch:    true,
		Alternatives:     nil,
	}
	v := ValidateEnhancement(e, "That's wrong.", "correct")
	if v == nil || v.Rule != RuleRegisterMatchInconsistent {
		t.Fatalf("expected %q, got %v", RuleRegisterMatchInconsistent, v)
	}
}

func TestReplayFiveSavedPayloads(t *testing.T) {
	cases := []struct {
		id          string
		text        string
		status      string
		rawJSON     string
		wantRule    EnhancementRule
		wantPass    bool
		wantTrigger bool
	}{
		{
			id:          "P05",
			text:        "He is the best student in our class.",
			status:      "correct",
			rawJSON:     `{"naturalness":{"assessment":"natural","score":5},"register":{"detected":"neutral","expected":"casual","match":false},"alternatives":[]}`,
			wantRule:    RuleMismatchNeedsAlternative,
			wantPass:    false,
			wantTrigger: true, // triggers repair because match=false and alts=0
		},
		{
			id:          "C06",
			text:        "What?",
			status:      "not_applicable",
			rawJSON:     `{"naturalness":{"assessment":"natural","score":5},"register":{"detected":"casual","expected":"neutral","match":false},"alternatives":[]}`,
			wantRule:    RuleMismatchNeedsAlternative,
			wantPass:    false,
			wantTrigger: true, // mismatch without alternatives
		},
		{
			id:          "H412",
			text:        "That's wrong.",
			status:      "not_applicable",
			rawJSON:     `{"naturalness":{"assessment":"natural","score":5},"register":{"detected":"casual","expected":"neutral","match":true},"alternatives":[]}`,
			wantRule:    RuleMismatchNeedsAlternative,
			wantPass:    false,
			wantTrigger: true, // detected (casual) != expected (neutral) derives match=false -> triggers repair
		},
		{
			id:          "C05",
			text:        "I need your help now.",
			status:      "not_applicable",
			rawJSON:     `{"naturalness":{"assessment":"natural","score":5},"register":{"detected":"neutral","expected":"neutral","match":true},"alternatives":[]}`,
			wantRule:    "",
			wantPass:    true,
			wantTrigger: false,
		},
		{
			id:          "H409",
			text:        "I need your help now.",
			status:      "not_applicable",
			rawJSON:     `{"naturalness":{"assessment":"natural","score":5},"register":{"detected":"neutral","expected":"neutral","match":true},"alternatives":[]}`,
			wantRule:    "",
			wantPass:    true,
			wantTrigger: false,
		},
	}

	for _, tc := range cases {
		args := jsonArgs(tc.rawJSON)
		enh := ParseEnhancementArgs(args)
		v := ValidateEnhancement(enh, tc.text, tc.status)
		if tc.wantPass {
			if v != nil {
				t.Errorf("%s: expected pass, got violation %s", tc.id, v.Rule)
			}
		} else {
			if v == nil {
				t.Errorf("%s: expected violation %s, but passed", tc.id, tc.wantRule)
			} else if v.Rule != tc.wantRule {
				t.Errorf("%s: violation rule = %s, want %s", tc.id, v.Rule, tc.wantRule)
			}
		}
	}
}

func TestRepairInstructionQuotesTheRule(t *testing.T) {
	v := &EnhancementViolation{
		Rule:        RuleMismatchNeedsAlternative,
		Instruction: "Give at least one alternative in the polite register.",
	}
	s := RepairInstruction(v)
	if !strings.Contains(s, string(RuleMismatchNeedsAlternative)) {
		t.Error("repair instruction must name the violated rule")
	}
	if !strings.Contains(s, "polite") {
		t.Error("repair instruction must carry the specific fix")
	}
	// It must be a narrow repair, not a re-run of the whole analysis.
	if strings.Contains(s, "Assess naturalness") {
		t.Error("repair instruction must not re-issue the full task prompt")
	}
}

func TestNormalizeForCompare(t *testing.T) {
	cases := map[string]string{
		"Give me the menu.":    "give me the menu",
		"  Give   me the menu": "give me the menu",
		"GIVE ME THE MENU!":    "give me the menu",
	}
	for in, want := range cases {
		if got := normalizeForCompare(in); got != want {
			t.Errorf("normalizeForCompare(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every rule name must be in the metric label set, or a new rule silently
// becomes "other" in telemetry and the failure is invisible. The label set
// lives in obs, so the check goes through its public surface: record a
// failure for each rule and confirm the rendered metric names it.
func TestAllRulesAreInTheMetricLabelSet(t *testing.T) {
	reg := obs.NewRegistry()
	m := obs.NewZifloMetrics(reg)
	for _, r := range []EnhancementRule{
		RuleMismatchNeedsAlternative,
		RuleStiffNeedsAlternative,
		RuleAlternativeIncomplete,
		RuleTooManyAlternatives,
		RuleAlternativeIsOriginal,
		RuleAlternativesRepeat,
	} {
		m.EnhancementValidatorFailure(string(r))
	}
	var buf strings.Builder
	if err := reg.Render(&buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	for _, r := range []EnhancementRule{
		RuleMismatchNeedsAlternative,
		RuleStiffNeedsAlternative,
		RuleAlternativeIncomplete,
		RuleTooManyAlternatives,
		RuleAlternativeIsOriginal,
		RuleAlternativesRepeat,
	} {
		if !strings.Contains(out, `rule="`+string(r)+`"`) {
			t.Errorf("rule %q folded into other; add it to obs.enhancementRules", r)
		}
	}
}
