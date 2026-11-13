// backend/internal/gemini/correction_filter_test.go
package gemini

import (
	"strings"
	"testing"
)

func TestBuildToolsHasTahap2Categories(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	tools := client.buildTools()
	if len(tools) == 0 || len(tools[0].FunctionDeclarations) == 0 {
		t.Fatal("no tool declarations")
	}
	decl := tools[0].FunctionDeclarations[0]
	errsProp, ok := decl.Parameters.Properties["errors"]
	if !ok || errsProp.Items == nil || errsProp.Items.Properties == nil {
		t.Fatal("errors schema missing")
	}
	props := errsProp.Items.Properties
	for _, want := range []string{"category", "original", "corrected", "why_wrong", "rule", "confidence", "likely_stt_error"} {
		// Accept legacy span_original/span_corrected as alias for original/corrected.
		if _, ok := props[want]; !ok {
			if want == "original" {
				if _, ok2 := props["span_original"]; ok2 {
					continue
				}
			}
			if want == "corrected" {
				if _, ok2 := props["span_corrected"]; ok2 {
					continue
				}
			}
			t.Errorf("errors schema missing property %q", want)
		}
	}
	catEnum := props["category"].Enum
	joined := strings.Join(catEnum, ",")
	for _, want := range []string{"verb_form", "preposition", "article", "word_form", "word_choice", "contraction", "plural", "word_order", "missing_word", "polite_phrase", "spelling", "vocabulary"} {
		if !strings.Contains(joined, want) {
			t.Errorf("category enum missing %q (got %v)", want, catEnum)
		}
	}
	if !strings.Contains(joined, "other") {
		t.Error("category enum must keep 'other' fallback")
	}
}

func TestBuildPromptHasTahap2Rules(t *testing.T) {
	prompt := BuildSystemPrompt("English", "Intermediate", "", "Kai", "")
	for _, want := range []string{
		"likely_stt_error",
		"Do not correct punctuation or capitalization",
		"short or one-word answer",
		"Max 2 corrections",
		"original == corrected",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing rule %q", want)
		}
	}
}

func TestFilterCorrections(t *testing.T) {
	cases := []struct {
		name     string
		input    []ErrorDetail
		wantKept int
	}{
		{
			name: "STT error dropped (cat but god)",
			input: []ErrorDetail{{
				SpanOriginal: "god", SpanCorrected: "goat",
				Category: "spelling", LikelySTTError: true, Confidence: 0.9,
			}},
			wantKept: 0,
		},
		{
			name: "low confidence dropped",
			input: []ErrorDetail{{
				SpanOriginal: "went", SpanCorrected: "go",
				Category: "verb_form", Confidence: 0.3,
			}},
			wantKept: 0,
		},
		{
			name: "identical dropped",
			input: []ErrorDetail{{
				SpanOriginal: "goat", SpanCorrected: "goat",
				Category: "vocabulary", Confidence: 0.95,
			}},
			wantKept: 0,
		},
		{
			name: "duplicate-word dropped (not cats, but cats)",
			input: []ErrorDetail{{
				SpanOriginal: "not cats, but cats", SpanCorrected: "not cats, but cats",
				Category: "word_choice", Confidence: 0.9,
			}},
			wantKept: 0,
		},
		{
			name: "valid kept",
			input: []ErrorDetail{{
				SpanOriginal: "go", SpanCorrected: "went",
				Category: "verb_form", WhyWrong: "Past action needs past verb.",
				Rule: "Use went for past.", Confidence: 0.95,
			}},
			wantKept: 1,
		},
	}
	for _, c := range cases {
		kept, dropped := FilterCorrections(c.input)
		if len(kept) != c.wantKept {
			t.Errorf("%s: kept=%d want %d (dropped=%d)", c.name, len(kept), c.wantKept, len(dropped))
		}
	}
}

func TestIsDuplicateWordCorrection(t *testing.T) {
	if !IsDuplicateWordCorrection("not cats, but cats", "not cats, but cats") {
		t.Error("identical duplicate should be true")
	}
	// Corrected only repeats a word from original without real fix.
	if !IsDuplicateWordCorrection("cat but god", "cats, but cats") {
		t.Error("duplicate-word cats/cats should be true")
	}
	if IsDuplicateWordCorrection("go", "went") {
		t.Error("go->went must not be duplicate")
	}
}

// A repeated word is a disfluency, not a grammar error. This was the only
// false positive in the 51-item hard corpus:
//
//	"Um I would like to uhm ask about the the refund policy please."
//	reported as: "the the" -> "the"
func TestFilterCorrectionsDropsStutterCorrections(t *testing.T) {
	cases := []struct {
		orig, corr string
		want       bool
	}{
		{"the the", "the", true},
		{"I I think so", "I think so", true},
		{"We we discussed it", "We discussed it", true},
		// Not stutters: real edits that happen to be short.
		{"I go", "I went", false},
		{"a umbrella", "an umbrella", false},
		{"the cat", "a cat", false},
		// Two removals, not one: out of scope for this rule.
		{"the the the", "the", false},
	}
	for _, c := range cases {
		if got := IsStutterCorrection(c.orig, c.corr); got != c.want {
			t.Errorf("IsStutterCorrection(%q, %q) = %v, want %v", c.orig, c.corr, got, c.want)
		}
	}
}

func TestFilterCorrectionsDropsStutterEndToEnd(t *testing.T) {
	kept, dropped := FilterCorrections([]ErrorDetail{{
		Original:  "the the",
		Corrected: "the",
		Category:  "article",
	}})
	if len(kept) != 0 {
		t.Errorf("a stutter correction must be dropped, kept %d", len(kept))
	}
	if len(dropped) != 1 {
		t.Fatalf("expected 1 dropped, got %d", len(dropped))
	}
}

func TestAmbiguityPolicyFlagsKeepsLowConfidence(t *testing.T) {
	// U07: simple present with "now" is routinely reported with low
	// confidence. The policy is authoritative, so the correction survives.
	kept, dropped := FilterCorrections([]ErrorDetail{{
		SpanOriginal: "go", SpanCorrected: "am going",
		Category: "verb_form", Confidence: 0.3,
	}})
	if len(kept) != 1 || len(dropped) != 0 {
		t.Fatalf("policy flag must keep the correction: kept=%d dropped=%d", len(kept), len(dropped))
	}
}

func TestAmbiguityPolicyToleratesDefensibleCollocation(t *testing.T) {
	// H304: "price is too expensive" is tolerated, even at high confidence.
	kept, dropped := FilterCorrections([]ErrorDetail{{
		SpanOriginal: "too expensive", SpanCorrected: "too high",
		Category: "collocation", Confidence: 0.95,
	}})
	if len(kept) != 0 || len(dropped) != 1 {
		t.Fatalf("policy tolerate must drop the correction: kept=%d dropped=%d", len(kept), len(dropped))
	}
}

func TestAmbiguityPolicyConditionalConfidence(t *testing.T) {
	// H206: tolerated below 0.85, kept at or above it.
	low := ErrorDetail{SpanOriginal: "boring", SpanCorrected: "bored", Category: "word_form", Confidence: 0.5}
	high := ErrorDetail{SpanOriginal: "boring", SpanCorrected: "bored", Category: "word_form", Confidence: 0.9}
	if d, _ := ambiguityDecisionFor(low); d != policyTolerate {
		t.Errorf("boring at 0.5 = %v, want tolerate", d)
	}
	if d, _ := ambiguityDecisionFor(high); d != policyFlag {
		t.Errorf("boring at 0.9 = %v, want flag", d)
	}
	kept, dropped := FilterCorrections([]ErrorDetail{low, high})
	if len(kept) != 1 || len(dropped) != 1 {
		t.Fatalf("conditional policy kept=%d dropped=%d, want 1/1", len(kept), len(dropped))
	}
}

func TestAmbiguityPolicyIgnoresUnlistedCorrections(t *testing.T) {
	for _, e := range []ErrorDetail{
		{SpanOriginal: "about", SpanCorrected: "of", Category: "word_choice", Confidence: 0.9},
		{SpanOriginal: "too expensive", SpanCorrected: "too high", Category: "word_choice", Confidence: 0.9},
	} {
		if d, _ := ambiguityDecisionFor(e); d != policyIgnore {
			t.Errorf("%q/%q = %v, want ignore (category must match)", e.Category, e.OriginalText(), d)
		}
	}
}

func TestAmbiguityPolicyNormalizesSpan(t *testing.T) {
	e := ErrorDetail{SpanOriginal: "  Have   been knowing. ", SpanCorrected: "have known", Category: "verb_form", Confidence: 0.4}
	if d, _ := ambiguityDecisionFor(e); d != policyFlag {
		t.Errorf("normalized span did not match table: %v", d)
	}
}

func TestAmbiguityPolicyIsMirroredInV2Prompt(t *testing.T) {
	prompt := BuildFeedbackRulesV2()
	for _, want := range []string{
		"AMBIGUITY POLICY",
		"discuss about",
		"the reason why is because",
		"I go to sleep now",
		"have been knowing",
		"too expensive",
		"boring",
	} {
		if !strings.Contains(strings.ToLower(prompt), strings.ToLower(want)) {
			t.Errorf("v2 prompt missing policy mirror %q", want)
		}
	}
}
