//go:build liveeval

package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
)

func TestLiveEnhancementAndRepairTokensMeasurement(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("set ZIFLO_LIVE_EVAL=1 to measure enhancement and repair tokens live")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	c.SetFeedbackProfile(FeedbackProfileV2)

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

	// Part 1: Measure 20 baseline enhancement calls
	t.Logf("=== PART 1: MEASURING 20 BASELINE ENHANCEMENT CALLS (models/gemini-3.8-live over Live WS) ===")
	type tokenSample struct {
		id        string
		text      string
		prompt    int
		candidate int
		total     int
		modelInfo string
	}
	var baselineSamples []tokenSample

	for i, it := range candidates {
		limiter.wait()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		endpoint := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(apiKey))
		conn, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
		if err != nil {
			cancel()
			t.Fatalf("dial failed: %v", err)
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

		var setupResp string
		// Read setupComplete
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				conn.Close()
				cancel()
				t.Fatalf("setup read failed: %v", err)
			}
			var f map[string]any
			if json.Unmarshal(raw, &f) == nil {
				if sc, ok := f["setupComplete"]; ok {
					b, _ := json.Marshal(sc)
					setupResp = string(b)
					break
				}
				if e, ok := f["error"]; ok {
					b, _ := json.Marshal(e)
					conn.Close()
					cancel()
					t.Fatalf("setup error: %s", string(b))
				}
			}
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
			// totalTokenCount only; candidatesTokenCount is 0 for tool calls.
			if um, ok := f["usageMetadata"].(map[string]any); ok {
				promptTok = int(numOf(um["promptTokenCount"]))
				candTok = int(numOf(um["candidatesTokenCount"]))
				totalTok = int(numOf(um["totalTokenCount"]))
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
		sample := tokenSample{
			id:        it.ID,
			text:      it.Text,
			prompt:    promptTok,
			candidate: candTok,
			total:     totalTok,
			modelInfo: setupResp,
		}
		baselineSamples = append(baselineSamples, sample)
		t.Logf("[Baseline %2d/20] ID=%-4s prompt=%4d cand=%3d total=%4d | setupComplete=%s",
			i+1, sample.id, sample.prompt, sample.candidate, sample.total, sample.modelInfo)
	}

	// Part 2: Measure 20 live repair calls
	t.Logf("\n=== PART 2: MEASURING 20 LIVE REPAIR CALLS ON OPEN LIVE SESSIONS ===")
	type repairSample struct {
		id            string
		prompt        int
		candidate     int
		total         int
		deltaPrompt   int
		repairedTotal int
	}
	var repairSamples []repairSample

	for i := 0; i < 20; i++ {
		it := candidates[i]
		limiter.wait()
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		endpoint := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(apiKey))
		conn, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
		if err != nil {
			cancel()
			t.Fatalf("dial failed: %v", err)
		}

		setup := BidiSetupMessage{Setup: SetupConfig{
			Model:             CanonicalModel,
			Tools:             buildEnhancementTools(),
			SystemInstruction: &SystemInstruction{Parts: []Part{{Text: BuildEnhancementPrompt(it.Scenario, it.Level)}}},
			GenerationConfig:  &GenerationConfig{ResponseModalities: []string{"AUDIO"}},
		}}
		_ = conn.WriteJSON(setup)
		// await setup
		for {
			_, msg, _ := conn.ReadMessage()
			var f map[string]any
			if json.Unmarshal(msg, &f) == nil && f["setupComplete"] != nil {
				break
			}
		}

		// Turn 1: initial text
		_ = conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": it.Text}})
		var t1Prompt, t1Total int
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
				t1Prompt = int(numOf(um["promptTokenCount"]))
				t1Total = int(numOf(um["totalTokenCount"]))
			}
			if sc, ok := f["serverContent"].(map[string]any); ok && sc["turnComplete"] == true {
				break
			}
			if tc, ok := f["toolCall"].(map[string]any); ok {
				calls, _ := tc["functionCalls"].([]any)
				var resp []any
				for _, rc := range calls {
					m, _ := rc.(map[string]any)
					resp = append(resp, map[string]any{"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"}})
				}
				conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
			}
		}

		// Turn 2: send repair instruction on the same connection
		repairInstruction := RepairInstruction(&EnhancementViolation{
			Rule:        RuleMismatchNeedsAlternative,
			Instruction: "You set register.match=false but returned no alternatives. Give at least one alternative in the polite register.",
		})
		limiter.wait()
		_ = conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": repairInstruction}})

		var t2Prompt, t2Cand, t2Total int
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
				t2Prompt = int(numOf(um["promptTokenCount"]))
				t2Cand = int(numOf(um["candidatesTokenCount"]))
				t2Total = int(numOf(um["totalTokenCount"]))
			}
			if sc, ok := f["serverContent"].(map[string]any); ok && sc["turnComplete"] == true {
				break
			}
			if tc, ok := f["toolCall"].(map[string]any); ok {
				calls, _ := tc["functionCalls"].([]any)
				var resp []any
				for _, rc := range calls {
					m, _ := rc.(map[string]any)
					resp = append(resp, map[string]any{"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"}})
				}
				conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
			}
		}
		conn.Close()
		cancel()

		limiter.record(t2Total)
		rs := repairSample{
			id:            it.ID,
			prompt:        t2Prompt,
			candidate:     t2Cand,
			total:         t2Total,
			deltaPrompt:   t2Prompt - t1Prompt,
			repairedTotal: t2Total,
		}
		repairSamples = append(repairSamples, rs)
		t.Logf("[Repair %2d/20] ID=%-4s Turn2Prompt=%4d (delta=+%3d) Cand=%3d Turn2Total=%4d (T1 Total=%4d)",
			i+1, rs.id, rs.prompt, rs.deltaPrompt, rs.candidate, rs.total, t1Total)
	}

	// Compute summaries
	sumP, sumC, sumT := 0, 0, 0
	for _, s := range baselineSamples {
		sumP += s.prompt
		sumC += s.candidate
		sumT += s.total
	}
	nB := len(baselineSamples)
	meanP := float64(sumP) / float64(nB)
	meanC := float64(sumC) / float64(nB)
	meanT := float64(sumT) / float64(nB)

	t.Logf("\n=================== 20 BASELINE SAMPLES (gemini-3.8-live Live WS) ===================")
	t.Logf("Index | Item ID | Prompt Tok | Candidate Tok | Total Tok | Setup Response")
	t.Logf("------|---------|------------|---------------|-----------|----------------")
	for idx, s := range baselineSamples {
		t.Logf("%5d | %-7s | %10d | %13d | %9d | %s", idx+1, s.id, s.prompt, s.candidate, s.total, s.modelInfo)
	}
	t.Logf("Mean Baseline: Prompt=%.1f, Cand=%.1f, Total=%.1f", meanP, meanC, meanT)

	sumRP, sumRC, sumRT := 0, 0, 0
	for _, r := range repairSamples {
		sumRP += r.prompt
		sumRC += r.candidate
		sumRT += r.total
	}
	nR := len(repairSamples)
	meanRP := float64(sumRP) / float64(nR)
	meanRC := float64(sumRC) / float64(nR)
	meanRT := float64(sumRT) / float64(nR)

	t.Logf("\n=================== 20 REPAIR SAMPLES (gemini-3.8-live Live WS) ===================")
	t.Logf("Index | Item ID | Turn 2 Prompt | Turn 2 Cand | Turn 2 Total | Delta Prompt vs T1")
	t.Logf("------|---------|---------------|-------------|--------------|--------------------")
	for idx, r := range repairSamples {
		t.Logf("%5d | %-7s | %13d | %11d | %12d | %+18d", idx+1, r.id, r.prompt, r.candidate, r.total, r.deltaPrompt)
	}
	t.Logf("Mean Repair Turn: Prompt=%.1f, Cand=%.1f, Total=%.1f", meanRP, meanRC, meanRT)
}
