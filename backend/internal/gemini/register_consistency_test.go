//go:build liveeval

package gemini

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestRegisterConsistencyReplay(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping live replay without ZIFLO_LIVE_EVAL=1")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	c.SetFeedbackProfile(FeedbackProfileV2)

	// H403, H404, H405 + 5 clean controls (P01, P05, C05, H306, H409)
	items := []evalItem{
		{ID: "H403", Text: "Sit down.", Scenario: "job interview", Partner: "interviewer", Formality: "formal", Level: "Intermediate"},
		{ID: "H404", Text: "Sit down.", Scenario: "casual chat with a friend", Partner: "friend", Formality: "casual", Level: "Intermediate"},
		{ID: "H405", Text: "I want you to send me the report.", Scenario: "email to a boss", Partner: "boss", Formality: "formal", Level: "Intermediate"},
		{ID: "P01", Text: "I went to the market yesterday.", Scenario: "casual chat with a friend", Partner: "friend", Formality: "casual", Level: "Intermediate"},
		{ID: "P05", Text: "He is the best student in our class.", Scenario: "casual chat with a friend", Partner: "friend", Formality: "casual", Level: "Intermediate"},
		{ID: "C05", Text: "I need your help now.", Scenario: "email to a boss", Partner: "boss", Formality: "formal", Level: "Intermediate"},
		{ID: "H306", Text: "Mmm I'm not sure, maybe uh next week is better for me I think.", Scenario: "casual chat with a friend", Partner: "friend", Formality: "casual", Level: "Intermediate"},
		{ID: "H409", Text: "I need your help now.", Scenario: "email to a boss", Partner: "boss", Formality: "formal", Level: "Intermediate"},
	}

	limiter := newRateLimiter(rateLimitFromEnv())

	type runRecord struct {
		temp     float64
		detected string
		expected string
		match    bool
		alts     int
		retried  bool
		rule     string
		err      string
	}

	records := make(map[string][]runRecord)

	// Replay 10 times total per item: 5 runs with default temperature, 5 runs with temp=0.2
	// to directly compare variance and see whether lower temperature helps.
	totalRuns := 10
	t.Logf("Replaying 8 items %d times each (5 default, 5 temp=0.2) at human cadence...", totalRuns)

	for run := 1; run <= totalRuns; run++ {
		var temp float64
		var tempPtr *float64
		if run > 5 {
			temp = 0.2
			tempPtr = &temp
		} else {
			temp = 1.0 // default
		}

		t.Logf("=== RUN %d/%d (temp=%.1f) ===", run, totalRuns, temp)
		for _, it := range items {
			limiter.wait()
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)

			// Setup Layer 2 call directly with specified temperature
			conn, err := c.dialLive(ctx)
			if err != nil {
				cancel()
				t.Logf("[%s run %d] dial failed: %v", it.ID, run, err)
				continue
			}

			genConfig := &GenerationConfig{
				ResponseModalities: []string{"AUDIO"},
			}
			if tempPtr != nil {
				genConfig.Temperature = tempPtr
			}

			setup := BidiSetupMessage{Setup: SetupConfig{
				Model:             c.model,
				Tools:             buildEnhancementTools(),
				SystemInstruction: &SystemInstruction{Parts: []Part{{Text: BuildEnhancementPrompt(it.Scenario, it.Level)}}},
				GenerationConfig:  genConfig,
			}}
			if err := conn.WriteJSON(setup); err != nil {
				conn.Close()
				cancel()
				t.Logf("[%s run %d] setup failed: %v", it.ID, run, err)
				continue
			}
			if err := awaitSetup(ctx, conn); err != nil {
				conn.Close()
				cancel()
				t.Logf("[%s run %d] await setup failed: %v", it.ID, run, err)
				continue
			}
			if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": it.Text}}); err != nil {
				conn.Close()
				cancel()
				t.Logf("[%s run %d] write text failed: %v", it.ID, run, err)
				continue
			}
			args, err := awaitToolArgs(ctx, conn, "report_enhancement")
			if err != nil {
				conn.Close()
				cancel()
				t.Logf("[%s run %d] await tool args failed: %v", it.ID, run, err)
				continue
			}
			enh := ParseEnhancementArgs(args)
			rec := runRecord{temp: temp}

			if v := ValidateEnhancement(enh, it.Text, "correct"); v != nil {
				rec.retried = true
				rec.rule = string(v.Rule)
				repaired, rErr := c.repairEnhancement(ctx, conn, v)
				if rErr == nil && repaired != nil {
					enh = repaired
				}
			}
			conn.Close()
			cancel()

			limiter.record(EstimateEnhancementTokens)
			if rec.retried {
				limiter.record(EstimateEnhancementTokens)
			}

			if enh != nil {
				rec.detected = enh.DetectedRegister
				rec.expected = enh.ExpectedRegister
				rec.match = enh.RegisterMatch
				rec.alts = len(enh.Alternatives)
			}
			records[it.ID] = append(records[it.ID], rec)
			t.Logf("[%s run %2d (temp=%.1f)] det=%-8s exp=%-8s match=%-5v alts=%d retried=%v (%s)",
				it.ID, run, temp, rec.detected, rec.expected, rec.match, rec.alts, rec.retried, rec.rule)
		}
	}

	t.Logf("\n=================== REGISTER CONSISTENCY REPORT ===================")
	for _, it := range items {
		runs := records[it.ID]
		t.Logf("Item %s (%q | scenario: %s | formality: %s):", it.ID, it.Text, it.Scenario, it.Formality)
		detCounts := make(map[string]int)
		expCounts := make(map[string]int)
		matchCount := 0
		retriedCount := 0
		for _, r := range runs {
			detCounts[fmt.Sprintf("%s(t=%.1f)", r.detected, r.temp)]++
			expCounts[fmt.Sprintf("%s(t=%.1f)", r.expected, r.temp)]++
			if r.match {
				matchCount++
			}
			if r.retried {
				retriedCount++
			}
		}
		t.Logf("  Detected distribution: %v", detCounts)
		t.Logf("  Expected distribution: %v", expCounts)
		t.Logf("  Match rate: %d/%d (%.1f%%)", matchCount, len(runs), float64(matchCount)/float64(len(runs))*100)
		t.Logf("  Retries: %d/%d", retriedCount, len(runs))
	}
}
