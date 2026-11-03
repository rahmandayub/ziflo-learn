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

	if admits != 7 || denies != 5 {
		t.Errorf("expected 7 admits and 5 denies, got %d admits and %d denies", admits, denies)
	}
}

func TestAdmissionSensitivityAt20_40_100(t *testing.T) {
	percentages := []int{20, 40, 100}
	turnTokens := []int{
		3996, 4012, 3980, 4050, 3975, 4020, 3990, 4010, 4005, 3995, 4030, 4015,
	}

	for _, pct := range percentages {
		cfg := &config.Config{
			FeedbackProfile:    gemini.FeedbackProfileV2,
			EnhancementTrigger: string(gemini.EnhancementAlways),
		}
		sess, _ := newCaptureSession(t, cfg)
		lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{
			V2BudgetPct: pct,
		})
		sess.SetLimiter(lim)
		sess.SetStyleSuggestions(true)
		sess.keyHash = "burst-test-user-key"

		admits := 0
		denies := 0

		for i, tok := range turnTokens {
			lim.Record(sess.keyHash, tok, false)
			data := gemini.LearningFeedbackData{
				Status:        "correct",
				Original:      "Give me the menu.",
				CorrectedFull: "Give me the menu.",
			}
			if sess.shouldDispatchEnhancement(data) {
				admits++
				lim.ReleaseEnhancement()
				lim.Record(sess.keyHash, gemini.EstimateEnhancementTokens, true)
			} else {
				denies++
			}
			_ = i
		}
		t.Logf("=== SENSITIVITY V2BudgetPct=%3d%%: Admits=%2d, Denies=%2d ===", pct, admits, denies)
	}
}
