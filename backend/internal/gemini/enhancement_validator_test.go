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

func TestAcceptableRegisterSetsAndTargetItems(t *testing.T) {
	// 1. Items that must NOT need repair or alternatives:
	// P01, P02, P05, P06, P08, P09, H510, H602, C02, H404
	acceptableCases := []struct {
		id        string
		text      string
		scenario  string
		formality string
		detected  string
		expected  string
	}{
		{"P01", "I went to the market yesterday.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"P02", "She likes coffee in the morning.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"P05", "He is the best student in our class.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"P06", "I arrived at the airport at five.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"P08", "There are many people here.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"P09", "I made a mistake in the test.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"H510", "She suggested taking the train.", "casual chat with a friend", "casual", "neutral", "casual"},
		{"H602", "the big one", "ordering at a restaurant", "polite", "casual", "polite"},
		{"C02", "Give me the menu.", "casual chat with a friend", "casual", "blunt", "casual"},
		{"H404", "Sit down.", "casual chat with a friend", "casual", "blunt", "casual"},
	}

	for _, tc := range acceptableCases {
		args := map[string]any{
			"naturalness": map[string]any{"score": 4.0, "assessment": "natural"},
			"register": map[string]any{
				"detected": tc.detected,
				"expected": tc.expected,
				"match":    false, // model initially emitted false due to strict string inequality
			},
			"alternatives": []any{}, // no alternatives provided
		}
		// ParseEnhancementArgs should determine that detected is acceptable in this context
		enh := ParseEnhancementArgs(args, tc.scenario, tc.formality)
		if enh != nil && !enh.RegisterMatch {
			t.Errorf("[%s] expected RegisterMatch=true for detected=%q in scenario=%q, got false",
				tc.id, tc.detected, tc.scenario)
		}
		// ValidateEnhancement must NOT trigger mismatch_needs_alternative or repair
		if v := ValidateEnhancement(enh, tc.text, "correct", tc.scenario, tc.formality); v != nil {
			t.Errorf("[%s] unexpected violation for acceptable item: %v (instruction: %s)", tc.id, v.Rule, v.Instruction)
		}
	}

	// 2. Items that MUST still be flagged as mismatches:
	// H403, H405, C05, C06, H409
	mismatchCases := []struct {
		id        string
		text      string
		scenario  string
		formality string
		detected  string
		expected  string
	}{
		{"H403", "Sit down.", "job interview", "formal", "blunt", "formal"},
		{"H405", "I want you to send me the report.", "email to a boss", "formal", "blunt", "formal"},
		{"C05", "I need your help now.", "email to a boss", "formal", "blunt", "formal"},
		{"C06", "What?", "customer service call", "polite", "blunt", "polite"},
		{"H409", "I need your help now.", "email to a boss", "formal", "blunt", "formal"},
	}

	for _, tc := range mismatchCases {
		args := map[string]any{
			"naturalness": map[string]any{"score": 3.0, "assessment": "unnatural"},
			"register": map[string]any{
				"detected": tc.detected,
				"expected": tc.expected,
				"match":    true, // model erroneously claimed match=true
			},
			"alternatives": []any{},
		}
		enh := ParseEnhancementArgs(args, tc.scenario, tc.formality)
		if enh == nil || enh.RegisterMatch {
			t.Errorf("[%s] expected RegisterMatch=false for detected=%q in scenario=%q, got true",
				tc.id, tc.detected, tc.scenario)
		}
		// Must fail validation when no alternative is provided
		v := ValidateEnhancement(enh, tc.text, "correct", tc.scenario, tc.formality)
		if v == nil {
			t.Errorf("[%s] expected validation failure for mismatch item, got nil", tc.id)
		} else if v.Rule != RuleMismatchNeedsAlternative && v.Rule != RuleRegisterMatchInconsistent {
			t.Errorf("[%s] expected mismatch rule violation, got %v", tc.id, v.Rule)
		}
	}

	// 3. H412 internal-consistency rule: "That's wrong." in email to boss claiming match=true with alts
	h412Args := map[string]any{
		"naturalness": map[string]any{"score": 3.0, "assessment": "unnatural"},
		"register": map[string]any{
			"detected": "blunt",
			"expected": "formal",
			"match":    true,
		},
		"alternatives": []any{
			map[string]any{
				"register":    "polite",
				"text":        "I think there might be an oversight.",
				"when_to_use": "In a formal email.",
				"why_better":  "More tactful.",
			},
		},
	}
	enhH412 := ParseEnhancementArgs(h412Args, "email to a boss", "formal")
	// If the parsed object still claimed match=true, ValidateEnhancement must reject it
	enhH412.RegisterMatch = true
	vH412 := ValidateEnhancement(enhH412, "That's wrong.", "correct", "email to a boss", "formal")
	if vH412 == nil || vH412.Rule != RuleRegisterMatchInconsistent {
		t.Errorf("expected RuleRegisterMatchInconsistent for H412, got %v", vH412)
	}
}

func TestUnknownScenarioPermissiveFallback(t *testing.T) {
	// Novel user scenarios and unknown formalities must fall back permissively to accepting
	// all standard registers, preventing spurious forced repairs or rewrites on open-ended topics.
	scenario := "exploring an ancient ruins site with a local guide"
	formality := "conversational" // not in formal/polite/casual/neutral

	registers := []string{"casual", "neutral", "polite", "formal", "blunt"}
	for _, reg := range registers {
		if !IsRegisterAcceptable(reg, scenario, formality) {
			t.Errorf("expected IsRegisterAcceptable=true for %q in novel scenario", reg)
		}

		args := map[string]any{
			"naturalness": map[string]any{"score": 4.0, "assessment": "natural"},
			"register": map[string]any{
				"detected": reg,
				"expected": "neutral",
				"match":    false, // model might think reg != expected
			},
			"praise":       "Great description!",
			"alternatives": []any{},
		}
		enh := ParseEnhancementArgs(args, scenario, formality)
		if enh == nil {
			t.Fatalf("ParseEnhancementArgs returned nil for register %q with praise", reg)
		}
		if !enh.RegisterMatch {
			t.Errorf("expected RegisterMatch=true under permissive fallback for register %q, got false", reg)
		}
		if v := ValidateEnhancement(enh, "Look at this structure.", "correct", scenario, formality); v != nil {
			t.Errorf("unexpected violation under permissive fallback for register %q: %v", reg, v.Rule)
		}
	}
}

func TestValidatorRequiresTranslationForBeginnerAndIntermediate(t *testing.T) {
	base := func() *Enhancement {
		return &Enhancement{
			NaturalnessScore: 3,
			RegisterMatch:    true,
			Alternatives:     []EnhancementAlternative{alt("polite", "Could I see the menu, please?")},
		}
	}
	for _, level := range []string{"Beginner", "Intermediate", "beginner"} {
		v := ValidateEnhancementWithLevel(base(), "Give me the menu.", "correct", level)
		if v == nil || v.Rule != RuleTranslationRequired {
			t.Fatalf("%s: expected %q, got %v", level, RuleTranslationRequired, v)
		}
		if !strings.Contains(v.Instruction, "Indonesian") {
			t.Errorf("%s: repair must ask for Indonesian, got %q", level, v.Instruction)
		}
	}

	translated := base()
	translated.Alternatives[0].TranslationID = "Boleh saya lihat menunya?"
	if v := ValidateEnhancementWithLevel(translated, "Give me the menu.", "correct", "Beginner"); v != nil {
		t.Errorf("translated alternative rejected: %v", v.Rule)
	}

	// Advanced is English-only by design; missing translation is not a failure.
	if v := ValidateEnhancementWithLevel(base(), "Give me the menu.", "correct", "Advanced"); v != nil {
		t.Errorf("Advanced must not require translation_id: %v", v.Rule)
	}
	// No level given: do not invent a requirement.
	if v := ValidateEnhancement(base(), "Give me the menu.", "correct"); v != nil {
		t.Errorf("level-less validation must not require translation_id: %v", v.Rule)
	}
}

func TestEnhancementPromptRequestsTranslationsForBILearners(t *testing.T) {
	for _, level := range []string{"Beginner", "Intermediate"} {
		p := BuildEnhancementPrompt("casual chat with a friend", level, "casual")
		if !strings.Contains(p, "translation_id") || !strings.Contains(p, "Indonesian") {
			t.Errorf("%s prompt missing translation requirement", level)
		}
	}
	advanced := BuildEnhancementPrompt("job interview", "Advanced", "formal")
	if strings.Contains(advanced, "MUST include translation_id") {
		t.Error("Advanced prompt must not require translation_id")
	}
}

func TestValidatorRejectsNewEntityInAlternative(t *testing.T) {
	cases := []struct {
		name, original, alternative string
	}{
		{"new place", "I went to the market yesterday morning.", "Yesterday morning I went to Bandung."},
		{"new number", "I have two brothers and one sister.", "I have three brothers and one sister."},
		{"new name", "I talked to my manager about the schedule.", "I talked to Sarah about the schedule."},
	}
	for _, c := range cases {
		e := &Enhancement{
			NaturalnessScore: 3,
			RegisterMatch:    true,
			Alternatives:     []EnhancementAlternative{alt("neutral", c.alternative)},
		}
		v := ValidateEnhancementWithLevel(e, c.original, "correct", "Advanced")
		if v == nil || v.Rule != RuleAlternativeNewEntity {
			t.Errorf("%s: expected %q, got %v", c.name, RuleAlternativeNewEntity, v)
		}
	}
}

func TestValidatorAllowsEntitiesTheLearnerSaid(t *testing.T) {
	e := &Enhancement{
		NaturalnessScore: 3,
		RegisterMatch:    true,
		Alternatives: []EnhancementAlternative{
			alt("neutral", "Yesterday morning I went to the market."),
		},
	}
	if v := ValidateEnhancementWithLevel(e, "I went to the market yesterday morning.", "correct", "Advanced"); v != nil {
		t.Fatalf("reused entity rejected: %v (%s)", v.Rule, v.Instruction)
	}
}

func TestValidatorBoundsAlternativeLength(t *testing.T) {
	original := "I want to discuss about my salary with the manager."
	long := "I would really like to have a proper conversation about my salary and the whole compensation package with the hiring manager."
	e := &Enhancement{
		NaturalnessScore: 3,
		RegisterMatch:    true,
		Alternatives:     []EnhancementAlternative{alt("formal", long)},
	}
	v := ValidateEnhancementWithLevel(e, original, "correct", "Advanced")
	if v == nil || v.Rule != RuleAlternativeTooLong {
		t.Fatalf("expected %q, got %v", RuleAlternativeTooLong, v)
	}

	// A fragment may be completed into a full sentence: no ratio applies.
	fragment := &Enhancement{
		NaturalnessScore: 3,
		RegisterMatch:    true,
		Alternatives:     []EnhancementAlternative{alt("neutral", "I usually prefer mornings because it is quiet.")},
	}
	if v := ValidateEnhancementWithLevel(fragment, "mornings", "correct", "Advanced"); v != nil {
		t.Fatalf("fragment completion rejected: %v", v)
	}
}

func TestValidatorNumberEquivalence(t *testing.T) {
	cases := []struct {
		name, original, alternative string
		wantRule                    EnhancementRule
	}{
		{"word for digit is same fact", "I have 20 years of experience.", "I have twenty years of experience.", ""},
		{"digit for word is same fact", "I have two brothers.", "I have 2 brothers.", ""},
		{"different number is new", "I have two brothers.", "I have three brothers.", RuleAlternativeNewEntity},
	}
	for _, c := range cases {
		e := &Enhancement{
			NaturalnessScore: 3, RegisterMatch: true,
			Alternatives: []EnhancementAlternative{alt("neutral", c.alternative)},
		}
		v := ValidateEnhancementWithLevel(e, c.original, "correct", "Advanced")
		if c.wantRule == "" {
			if v != nil {
				t.Errorf("%s: unexpected violation %v", c.name, v.Rule)
			}
			continue
		}
		if v == nil || v.Rule != c.wantRule {
			t.Errorf("%s: got %v, want %q", c.name, v, c.wantRule)
		}
	}
}
