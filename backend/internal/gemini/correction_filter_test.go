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
				SpanOriginal: "go", SpanCorrected: "went",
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
