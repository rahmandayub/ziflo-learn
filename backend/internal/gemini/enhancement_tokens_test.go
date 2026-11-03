package gemini

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestLiveEnhancementTokensMeasurement(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("set ZIFLO_LIVE_EVAL=1 to measure enhancement tokens live")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	c.SetFeedbackProfile(FeedbackProfileV2)

	// Load 20 clean items that trigger enhancement (status == "correct")
	corpusPath := "../../../tools/feedback-eval/corpus.jsonl"
	items, err := loadCorpus(corpusPath)
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}

	var candidates []evalItem
	for _, it := range items {
		if !it.Gold.HasError && it.Gold.ShouldSuggest {
			candidates = append(candidates, it)
		}
	}
	for _, it := range items {
		if !it.Gold.HasError && !it.Gold.ShouldSuggest {
			candidates = append(candidates, it)
		}
	}
	if len(candidates) < 20 {
		t.Fatalf("not enough candidates: %d", len(candidates))
	}
	candidates = candidates[:20]

	limiter := newRateLimiter(rateLimitFromEnv())

	var promptTokensList, candidateTokensList, totalTokensList []int

	for i, it := range candidates {
		limiter.wait()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		conn, err := c.dialLive(ctx)
		if err != nil {
			cancel()
			t.Fatalf("dialLive failed: %v", err)
		}
		setup := BidiSetupMessage{Setup: SetupConfig{
			Model:             CanonicalModel,
			Tools:             buildEnhancementTools(),
			SystemInstruction: &SystemInstruction{Parts: []Part{{Text: BuildEnhancementPrompt(it.Scenario, it.Level)}}},
			GenerationConfig:  &GenerationConfig{ResponseModalities: []string{"AUDIO"}},
		}}
		if err := conn.WriteJSON(setup); err != nil {
			conn.Close()
			cancel()
			t.Fatalf("setup write failed: %v", err)
		}
		if err := awaitSetup(ctx, conn); err != nil {
			conn.Close()
			cancel()
			t.Fatalf("setup await failed: %v", err)
		}
		if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": it.Text}}); err != nil {
			conn.Close()
			cancel()
			t.Fatalf("text write failed: %v", err)
		}

		var promptTok, candTok, totalTok int
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var f map[string]any
			if json.Unmarshal(raw, &f) != nil {
				continue
			}
			if um, ok := f["usageMetadata"].(map[string]any); ok {
				promptTok = int(numOf(um["promptTokenCount"]))
				candTok = int(numOf(um["candidatesTokenCount"]))
				totalTok = int(numOf(um["totalTokenCount"]))
				if totalTok == 0 {
					totalTok = promptTok + candTok
				}
			}
			if sc, ok := f["serverContent"].(map[string]any); ok {
				if done, _ := sc["turnComplete"].(bool); done {
					break
				}
			}
			if tc, ok := f["toolCall"].(map[string]any); ok {
				calls, _ := tc["functionCalls"].([]any)
				var resp []any
				for _, rc := range calls {
					m, _ := rc.(map[string]any)
					resp = append(resp, map[string]any{
						"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"},
					})
				}
				conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
			}
		}
		conn.Close()
		cancel()

		limiter.record(totalTok)
		promptTokensList = append(promptTokensList, promptTok)
		candidateTokensList = append(candidateTokensList, candTok)
		totalTokensList = append(totalTokensList, totalTok)

		t.Logf("[%2d/20] ID=%s prompt=%d cand=%d total=%d (%q)", i+1, it.ID, promptTok, candTok, totalTok, it.Text)
	}

	sumP, sumC, sumT := 0, 0, 0
	for j := 0; j < len(totalTokensList); j++ {
		sumP += promptTokensList[j]
		sumC += candidateTokensList[j]
		sumT += totalTokensList[j]
	}
	n := len(totalTokensList)
	meanP := float64(sumP) / float64(n)
	meanC := float64(sumC) / float64(n)
	meanT := float64(sumT) / float64(n)

	t.Logf("=== GEMINI-3.8-LIVE ENHANCEMENT TOKEN USAGE (n=%d) ===", n)
	t.Logf("Mean Prompt Tokens:    %.1f", meanP)
	t.Logf("Mean Candidate Tokens: %.1f", meanC)
	t.Logf("Mean Total Tokens:     %.1f", meanT)
}
