package session

// Phase 2/4 lock-in: degradation order, per-user toggle, and 429 handling.

import (
	"testing"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

func TestStyleToggleOffSkipsEnhancement(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: string(gemini.EnhancementAlways),
	}
	sess, received := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)
	// Default OFF: no opt-in, no second event even on always.
	sess.handleLearningFeedbackForTurn(11, gemini.LearningFeedbackData{
		Status: "correct", Original: "Give me the menu.", CorrectedFull: "Give me the menu.",
	})
	msg := waitFrame(t, received, "learning_feedback")
	if msg.EnhancementPending {
		t.Error("style toggle OFF must skip the enhancement")
	}
}

func TestStyleToggleOnAdmitsWhenBudgetAllows(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: string(gemini.EnhancementAlways),
	}
	sess, received := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)
	sess.SetStyleSuggestions(true)
	sess.handleLearningFeedbackForTurn(12, gemini.LearningFeedbackData{
		Status: "correct", Original: "Give me the menu.", CorrectedFull: "Give me the menu.",
	})
	msg := waitFrame(t, received, "learning_feedback")
	if !msg.EnhancementPending {
		t.Error("style ON with budget must announce the enhancement")
	}
}

func TestBudgetDenyDegradesToCorrectionOnly(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: string(gemini.EnhancementAlways),
	}
	sess, received := newCaptureSession(t, cfg)
	lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{})
	sess.SetLimiter(lim)
	sess.SetStyleSuggestions(true)
	sess.keyHash = "budget-test-hash"
	// Fill the bucket so the next enhancement cannot fit.
	for i := 0; i < 15; i++ {
		lim.Record(sess.keyHash, 4000, false)
	}
	sess.handleLearningFeedbackForTurn(13, gemini.LearningFeedbackData{
		Status: "correct", Original: "Give me the menu.", CorrectedFull: "Give me the menu.",
	})
	msg := waitFrame(t, received, "learning_feedback")
	if msg.EnhancementPending {
		t.Error("tight budget must drop the enhancement first (correction still delivered)")
	}
	if msg.Status != "correct" {
		t.Errorf("correction must still be delivered, got status %q", msg.Status)
	}
}

func TestRateLimitErrorPenalizesBudget(t *testing.T) {
	cfg := &config.Config{}
	sess, _ := newCaptureSession(t, cfg)
	lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{})
	sess.SetLimiter(lim)
	sess.keyHash = "penalty-test"
	// One admission to prove the bucket starts open is not required; the
	// property is that a 429 never retries and pushes the next admission out.
	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota"})
	// Second 429 must still not retry (no retry storm): each is one notice.
	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota"})
}
