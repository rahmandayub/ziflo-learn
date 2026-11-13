package session

import (
	"testing"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

func TestAdmissionBurstThroughSession(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: string(gemini.EnhancementAlways),
	}
	sess, _ := newCaptureSession(t, cfg)
	lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{})
	sess.SetLimiter(lim)
	sess.SetStyleSuggestions(true)
	sess.keyHash = "burst-test-user-key"

	// 12 turns in 1 minute with recorded token usage (~4000 tokens/turn main, ~1000 enhancement)
	turnTokens := []int{
		3996, 4012, 3980, 4050, 3975, 4020, 3990, 4010, 4005, 3995, 4030, 4015,
	}

	admits := 0
	denies := 0

	t.Logf("Simulating 12 turns/min burst through shouldDispatchEnhancement...")
	for i, tok := range turnTokens {
		// Main turn finishes and records tokens
		lim.Record(sess.keyHash, tok, false)

		data := gemini.LearningFeedbackData{
			Status:        "correct",
			Original:      "Give me the menu.",
			CorrectedFull: "Give me the menu.",
		}
		admitted := sess.shouldDispatchEnhancement(data)
		if admitted {
			admits++
			lim.ReleaseEnhancement()
			lim.Record(sess.keyHash, gemini.EstimateEnhancementTokens, true)
			t.Logf("Turn %2d: tok=%d -> ADMITTED (total admits: %d)", i+1, tok, admits)
		} else {
			denies++
			t.Logf("Turn %2d: tok=%d -> DENIED (total denies: %d)", i+1, tok, denies)
		}
	}

	t.Logf("=== SESSION ADMISSION RESULTS (12 turns/min) ===")
	t.Logf("Total turns: %d", len(turnTokens))
	t.Logf("Admits: %d", admits)
	t.Logf("Denies: %d", denies)

	if admits+denies != len(turnTokens) {
		t.Errorf("every turn must be accounted for, got %d admits and %d denies", admits, denies)
	}
	if admits == 0 || denies == 0 {
		t.Errorf("a 12-turn burst must both admit and degrade, got %d admits and %d denies", admits, denies)
	}
}
