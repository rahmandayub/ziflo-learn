package gemini

import "testing"

func TestParseLearningFeedbackArgsNormalizesMislabeledCorrectionStatus(t *testing.T) {
	for _, rawStatus := range []string{"", "correct", "not_applicable"} {
		data := ParseLearningFeedbackArgs(map[string]interface{}{
			"status":         rawStatus,
			"original":       "Yesterday I go to the store.",
			"corrected_full": "Yesterday I went to the store.",
			"errors": []interface{}{
				map[string]interface{}{
					"original":   "go",
					"corrected":  "went",
					"category":   "verb_form",
					"why_wrong":  "Use past tense for yesterday.",
					"rule":       "Past actions take past tense.",
					"confidence": 0.95,
				},
			},
		})
		if data.Status != "corrected" {
			t.Errorf("rawStatus=%q: got status=%q, want %q", rawStatus, data.Status, "corrected")
		}
		if len(data.Errors) != 1 {
			t.Errorf("rawStatus=%q: got %d errors, want 1", rawStatus, len(data.Errors))
		}
	}
}

func TestParseLearningFeedbackArgsPreservesKickoffAsNotApplicable(t *testing.T) {
	data := ParseLearningFeedbackArgs(map[string]interface{}{
		"status":         "not_applicable",
		"original":       "kickoff",
		"corrected_full": "Hello!",
		"errors": []interface{}{
			map[string]interface{}{
				"original":   "kickoff",
				"corrected":  "Hello!",
				"category":   "other",
				"confidence": 0.95,
			},
		},
	})
	if data.Status != "not_applicable" {
		t.Fatalf("kickoff status = %q, want not_applicable", data.Status)
	}
	if len(data.Errors) != 0 {
		t.Fatalf("kickoff must not emit errors, got %d", len(data.Errors))
	}
}
