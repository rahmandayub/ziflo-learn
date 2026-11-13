// backend/internal/session/session_test.go
package session

import (
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
)

func TestSessionForwardsLearningFeedback(t *testing.T) {
	sess, receivedMsgs := newSessionWithClient(t)

	// Simulate learning feedback callback
	sess.handleLearningFeedback(gemini.LearningFeedbackData{
		Status:        "corrected",
		Original:      "Yesterday I go to market",
		CorrectedFull: "Yesterday I went to the market",
		Suggestions: &gemini.TurnSuggestions{
			Stage1: []gemini.SuggestionItem{{Text: "Think about yesterday.", TranslationID: "Pikirkan tentang kemarin."}},
			Stage2: []gemini.SuggestionItem{{Text: "I usually...", TranslationID: "Saya biasanya..."}},
			Stage3: []gemini.SuggestionItem{{Text: "Yesterday I went there.", TranslationID: "Kemarin saya pergi ke sana."}},
		},
		LegacyOriginal:    "go",
		LegacyReplacement: "went",
		LegacyFeedback:    "Try 'went' for past actions",
		LegacyCategory:    "grammar",
	})

	select {
	case msg := <-receivedMsgs:
		if msg.Type != "learning_feedback" {
			t.Errorf("Expected type learning_feedback, got %s", msg.Type)
		}
		if msg.Status != "corrected" {
			t.Errorf("Expected status 'corrected', got %s", msg.Status)
		}
		if msg.Suggestions == nil || len(msg.Suggestions.Stage3) != 1 || msg.Suggestions.Stage3[0].Text != "Yesterday I went there." {
			t.Errorf("Expected forwarded suggestions in ServerMessage, got: %+v", msg.Suggestions)
		}
		if msg.Correction == nil || msg.Correction.Original != "go" || msg.Correction.Replacement != "went" {
			t.Errorf("Unexpected correction: %+v", msg.Correction)
		}
		if msg.Feedback != "Try 'went' for past actions" {
			t.Errorf("Unexpected feedback: %s", msg.Feedback)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("Timed out waiting for forwarded learning_feedback message")
	}
}
