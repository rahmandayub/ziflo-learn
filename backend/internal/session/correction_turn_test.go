// backend/internal/session/correction_turn_test.go
package session

import (
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
)

// Grammar feedback must name the turn it describes. Without the id the browser
// can only guess "newest user bubble", which is how a correction ended up under
// the wrong message (and after Kai had already replied).
func TestLearningFeedbackCarriesCompletedTurnID(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.handleClientMessage(turnMsg(t, "turn_start", 5), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 5), time.Now())
	sess.handleLearningFeedback(gemini.LearningFeedbackData{
		Status:            "corrected",
		Original:          "Yesterday I go to market",
		CorrectedFull:     "Yesterday I went to the market",
		LegacyOriginal:    "go",
		LegacyReplacement: "went",
	})

	select {
	case msg := <-received:
		if msg.Type != "learning_feedback" {
			t.Fatalf("expected learning_feedback, got %q", msg.Type)
		}
		if msg.TurnID != 5 {
			t.Errorf("feedback must carry the turn it describes, got %d want 5", msg.TurnID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for learning_feedback")
	}
}

// A late tool call can land after the learner already opened the next turn.
// The correction still belongs to the turn that just closed.
func TestLateFeedbackStaysOnTheClosedTurn(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.handleClientMessage(turnMsg(t, "turn_start", 8), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 8), time.Now())
	// Learner barges in before the tool call arrives.
	sess.handleClientMessage(turnMsg(t, "turn_start", 9), time.Now())

	sess.handleLearningFeedback(gemini.LearningFeedbackData{
		Status:   "corrected",
		Original: "I has two cat",
	})

	select {
	case msg := <-received:
		if msg.TurnID != 8 {
			t.Errorf("late feedback must stay on turn 8, got %d", msg.TurnID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for learning_feedback")
	}
}

// Typed input has no activityEnd, so it must record its own completion. Without
// that, feedback for a typed turn that follows voice turns names the previous
// voice turn and the browser attaches the correction to the wrong bubble.
func TestTypedFeedbackCarriesItsOwnTurnID(t *testing.T) {
	sess, received := newSessionWithClient(t)

	// A voice turn closes first and sets the last completed turn to 1.
	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 1), time.Now())

	typed := clientMsg(t, "text_chunk")
	typed.TurnID = 2
	typed.Data = map[string]any{"text": "I goes home"}
	sess.cfg.MaxTextLen = 200
	sess.handleClientMessage(typed, time.Now())

	sess.handleLearningFeedback(gemini.LearningFeedbackData{
		Status:        "corrected",
		Original:      "I goes home",
		CorrectedFull: "I go home",
	})

	select {
	case msg := <-received:
		if msg.Type != "learning_feedback" {
			t.Fatalf("expected learning_feedback, got %q", msg.Type)
		}
		if msg.TurnID != 2 {
			t.Errorf("typed feedback must carry its own turn, got %d want 2", msg.TurnID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for learning_feedback")
	}
}

// Transcriptions must carry the turn id too, so the browser appends late words
// to the turn that produced them rather than to the newest bubble.
func TestTranscriptionCarriesTurnID(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.handleClientMessage(turnMsg(t, "turn_start", 12), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 12), time.Now())

	// Drive the callback the same way readLoop does.
	sess.handleTranscription("user", "Can I using a card")

	select {
	case msg := <-received:
		if msg.Type != "transcript" {
			t.Fatalf("expected transcript, got %q", msg.Type)
		}
		if msg.TurnID != 12 {
			t.Errorf("transcript must carry the turn id, got %d want 12", msg.TurnID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for transcript")
	}
}
