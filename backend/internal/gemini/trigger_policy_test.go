//go:build liveeval

package gemini

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestEnhanceOriginalVsCorrectedFullLive(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping live trigger test without ZIFLO_LIVE_EVAL=1")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	items, err := loadCorpus("../../../tools/feedback-eval/corpus.jsonl")
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}

	// Filter to error items that have grammatical errors
	var errorItems []evalItem
	for _, it := range items {
		if it.Gold.HasError && len(it.Gold.Errors) > 0 {
			errorItems = append(errorItems, it)
		}
	}
	if len(errorItems) > 10 {
		errorItems = errorItems[:10]
	}

	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	c.SetFeedbackProfile(FeedbackProfileV2)

	limiter := newRateLimiter(rateLimitFromEnv())

	t.Logf("Testing Enhancement of Original vs CorrectedFull on %d error items...", len(errorItems))

	for i, it := range errorItems {
		// First get the Layer 1 corrected_full
		limiter.wait()
		setup := c.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		resL1 := runOneTurn(apiKey, CanonicalModel, setup, it)
		limiter.record(resL1.TotalTokens)

		var l1Payload struct {
			Status        string `json:"status"`
			CorrectedFull string `json:"corrected_full"`
			Original      string `json:"original"`
		}
		_ = json.Unmarshal([]byte(resL1.Raw), &l1Payload)

		if l1Payload.Status != "corrected" || l1Payload.CorrectedFull == "" {
			t.Logf("[%2d/%d] ID=%s skipped (status=%s)", i+1, len(errorItems), it.ID, l1Payload.Status)
			continue
		}

		// A: Enhance Original (what production does now)
		limiter.wait()
		ctxA, cancelA := context.WithTimeout(context.Background(), 25*time.Second)
		reqA := EnhancementRequest{
			Text:             it.Text, // Original ungrammatical text
			Scenario:         it.Scenario,
			Level:            it.Level,
			CorrectionStatus: "corrected",
		}
		resA := c.AnalyzeEnhancement(ctxA, reqA)
		cancelA()

		// B: Enhance CorrectedFull (the proposed fix)
		limiter.wait()
		ctxB, cancelB := context.WithTimeout(context.Background(), 25*time.Second)
		reqB := EnhancementRequest{
			Text:             l1Payload.CorrectedFull, // Cleaned grammatical text
			Scenario:         it.Scenario,
			Level:            it.Level,
			CorrectionStatus: "corrected",
		}
		resB := c.AnalyzeEnhancement(ctxB, reqB)
		cancelB()

		t.Logf("\n--- [%2d/%d] ID=%s | Scenario: %s ---", i+1, len(errorItems), it.ID, it.Scenario)
		t.Logf("  Learner input (Original):       %q", it.Text)
		t.Logf("  L1 CorrectedFull:               %q", l1Payload.CorrectedFull)

		if resA.Enhancement != nil {
			t.Logf("  [Enhance Original]      alts=%d score=%.1f issue=%q",
				len(resA.Enhancement.Alternatives), resA.Enhancement.NaturalnessScore, resA.Enhancement.NaturalnessIssue)
			for j, alt := range resA.Enhancement.Alternatives {
				t.Logf("    A%d (%s): %q (%s)", j+1, alt.Register, alt.Text, alt.WhyBetter)
			}
		} else {
			t.Logf("  [Enhance Original]      nil enhancement (err=%v)", resA.Err)
		}

		if resB.Enhancement != nil {
			t.Logf("  [Enhance CorrectedFull] alts=%d score=%.1f issue=%q",
				len(resB.Enhancement.Alternatives), resB.Enhancement.NaturalnessScore, resB.Enhancement.NaturalnessIssue)
			for j, alt := range resB.Enhancement.Alternatives {
				t.Logf("    B%d (%s): %q (%s)", j+1, alt.Register, alt.Text, alt.WhyBetter)
			}
		} else {
			t.Logf("  [Enhance CorrectedFull] nil enhancement (err=%v)", resB.Err)
		}
	}
}

func TestTriggerPoliciesStratifiedLive(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping live trigger test without ZIFLO_LIVE_EVAL=1")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	items, err := loadCorpus("../../../tools/feedback-eval/corpus.jsonl")
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}

	// Build stratified subset of 30 items: 15 clean, 15 error
	var cleanItems, errorItems []evalItem
	for _, it := range items {
		if !it.Gold.HasError && len(cleanItems) < 15 {
			cleanItems = append(cleanItems, it)
		} else if it.Gold.HasError && len(errorItems) < 15 {
			errorItems = append(errorItems, it)
		}
	}
	subset := append(cleanItems, errorItems...)

	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	c.SetFeedbackProfile(FeedbackProfileV2)

	limiter := newRateLimiter(rateLimitFromEnv())

	type turnMetrics struct {
		id           string
		isError      bool
		status       string
		l1Tokens     int
		l2Tokens     int
		l2Latency    int64
		hasAlt       bool
		altCount     int
		falseTrigger bool
	}

	var results []turnMetrics

	t.Logf("Running stratified measurement across %d items (15 clean, 15 error)...", len(subset))
	for i, it := range subset {
		// Run Layer 1
		limiter.wait()
		setup := c.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		resL1 := runOneTurn(apiKey, CanonicalModel, setup, it)
		limiter.record(resL1.TotalTokens)

		var l1Payload struct {
			Status        string `json:"status"`
			CorrectedFull string `json:"corrected_full"`
			Original      string `json:"original"`
		}
		_ = json.Unmarshal([]byte(resL1.Raw), &l1Payload)

		// Run Layer 2 (Enhancement)
		textToEnhance := it.Text
		if l1Payload.Status == "corrected" && l1Payload.CorrectedFull != "" {
			textToEnhance = l1Payload.CorrectedFull
		}

		limiter.wait()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		req := EnhancementRequest{
			Text:             textToEnhance,
			Scenario:         it.Scenario,
			Level:            it.Level,
			CorrectionStatus: l1Payload.Status,
		}
		resL2 := c.AnalyzeEnhancement(ctx, req)
		cancel()

		hasAlt := false
		altCount := 0
		detectedReg := ""
		if resL2.Enhancement != nil {
			hasAlt = len(resL2.Enhancement.Alternatives) > 0
			altCount = len(resL2.Enhancement.Alternatives)
			detectedReg = resL2.Enhancement.DetectedRegister
		}

		// False trigger: clean sentence that was acceptable for scenario but received alternatives
		falseTrigger := false
		if !it.Gold.HasError && !it.Gold.ShouldSuggest && hasAlt {
			acc := AcceptableRegisters(it.Scenario, it.Formality)
			if acc[detectedReg] {
				falseTrigger = true
			}
		}

		// Layer 2 tokens is ~1,489 when dispatched
		l2Tok := 1489
		if resL2.Err != nil {
			l2Tok = 0
		}

		m := turnMetrics{
			id:           it.ID,
			isError:      it.Gold.HasError,
			status:       l1Payload.Status,
			l1Tokens:     resL1.TotalTokens,
			l2Tokens:     l2Tok,
			l2Latency:    resL2.LatencyMS,
			hasAlt:       hasAlt,
			altCount:     altCount,
			falseTrigger: falseTrigger,
		}
		results = append(results, m)
		t.Logf("[%2d/%d] ID=%-4s isErr=%-5v status=%-9s | L1tok=%4d L2lat=%4dms alts=%d falseTrig=%v",
			i+1, len(subset), it.ID, it.Gold.HasError, l1Payload.Status, resL1.TotalTokens, resL2.LatencyMS, altCount, falseTrigger)
	}

	policies := []string{"mismatch", "corrected-or-correct", "always"}
	for _, pol := range policies {
		dispatched := 0
		falseTrigCount := 0
		totalTokens := 0
		var latencies []int64

		for _, r := range results {
			turnTok := r.l1Tokens

			shouldDisp := false
			switch pol {
			case "mismatch":
				shouldDisp = r.status == "correct"
			case "corrected-or-correct":
				shouldDisp = r.status == "correct" || r.status == "corrected"
			case "always":
				shouldDisp = true
			}

			if shouldDisp {
				dispatched++
				turnTok += r.l2Tokens
				if r.l2Latency > 0 {
					latencies = append(latencies, r.l2Latency)
				}
				if r.falseTrigger {
					falseTrigCount++
				}
			}
			totalTokens += turnTok
		}

		p50 := nearestRankP(latencies, 50)
		p95 := nearestRankP(latencies, 95)
		dispRate := float64(dispatched) / float64(len(results)) * 100.0
		meanTok := float64(totalTokens) / float64(len(results))
		ftRate := float64(falseTrigCount) / float64(len(cleanItems)) * 100.0

		t.Logf("\n=== POLICY: %s (n=%d) ===", pol, len(results))
		t.Logf("  Dispatched:       %d/%d (%.1f%%)", dispatched, len(results), dispRate)
		t.Logf("  False triggers:   %d (%.1f%% of clean)", falseTrigCount, ftRate)
		t.Logf("  Mean tokens/turn: %.1f", meanTok)
		t.Logf("  Time to alt:      p50 = %d ms | p95 = %d ms (n=%d)", p50, p95, len(latencies))
	}
}
