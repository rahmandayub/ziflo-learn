package session

import (
	"testing"

	"ziflo/backend/internal/gemini"
)

func TestEnhancementTextUsesCorrectedFullForCorrectedTurns(t *testing.T) {
	cases := []struct {
		name     string
		trigger  gemini.EnhancementTrigger
		status   string
		original string
		fixed    string
		want     string
	}{
		{
			name:    "corrected-or-correct rewrites the fixed sentence",
			trigger: gemini.EnhancementCorrectedOrCorrect, status: "corrected",
			original: "I want to discuss about my salary.",
			fixed:    "I want to discuss my salary.",
			want:     "I want to discuss my salary.",
		},
		{
			name:    "corrected-or-correct keeps clean turns as-is",
			trigger: gemini.EnhancementCorrectedOrCorrect, status: "correct",
			original: "I usually prefer mornings.", fixed: "I usually prefer mornings.",
			want: "I usually prefer mornings.",
		},
		{
			name:    "shipped mismatch trigger is untouched",
			trigger: gemini.EnhancementMismatch, status: "corrected",
			original: "I want to discuss about my salary.",
			fixed:    "I want to discuss my salary.",
			want:     "I want to discuss about my salary.",
		},
		{
			name:    "empty corrected_full falls back to original",
			trigger: gemini.EnhancementCorrectedOrCorrect, status: "corrected",
			original: "He go home.", fixed: "   ",
			want: "He go home.",
		},
	}
	for _, c := range cases {
		if got := enhancementText(c.trigger, c.status, c.original, c.fixed); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
