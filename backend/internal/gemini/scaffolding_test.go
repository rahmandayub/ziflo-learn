package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
)

func nearestRankP(samples []int64, pct float64) int64 {
	if len(samples) == 0 {
		return 0
	}
	s := make([]int64, len(samples))
	copy(s, samples)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	idx := int(math.Ceil(pct/100.0*float64(len(s)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s) {
		idx = len(s) - 1
	}
	return s[idx]
}

func TestScaffoldingRequiredVsOptional(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping scaffolding test without ZIFLO_LIVE_EVAL=1")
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

	// Filter clean items (status=correct turns)
	var cleanItems []evalItem
	for _, it := range items {
		if !it.Gold.HasError && strings.TrimSpace(it.Text) != "" {
			cleanItems = append(cleanItems, it)
		}
	}
	if len(cleanItems) > 30 {
		cleanItems = cleanItems[:30]
	}

	limiter := newRateLimiter(rateLimitFromEnv())

	type scaffoldMode int
	const (
		modeOptional scaffoldMode = iota
		modeRequiredFull
		modeRequiredStage1Only
	)

	// Helper to run turn with specific schema
	runSchemaTurn := func(it evalItem, mode scaffoldMode) (int64, bool) {
		limiter.wait()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		endpoint := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(apiKey))
		conn, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
		if err != nil {
			return 0, false
		}
		defer conn.Close()

		c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
		c.SetFeedbackProfile(FeedbackProfileV2)

		tools := c.buildToolsV2()
		if len(tools) > 0 && len(tools[0].FunctionDeclarations) > 0 {
			decl := &tools[0].FunctionDeclarations[0]
			params := *decl.Parameters
			switch mode {
			case modeRequiredFull:
				params.Required = []string{"status", "original", "corrected_full", "suggestions"}
			case modeRequiredStage1Only:
				params.Required = []string{"status", "original", "corrected_full", "suggestions"}
				item := func(desc string) SchemaProperty {
					return SchemaProperty{
						Type:        "OBJECT",
						Description: desc,
						Properties: map[string]SchemaProperty{
							"text":           {Type: "STRING", Description: "The scaffolding text."},
							"translation_id": {Type: "STRING", Description: "Indonesian translation (Beginner/Intermediate only)."},
						},
						Required: []string{"text"},
					}
				}
				params.Properties["suggestions"] = SchemaProperty{
					Type:        "OBJECT",
					Description: "Scaffolding hints for answering Kai's next question.",
					Properties: map[string]SchemaProperty{
						"stage_1": {
							Type:        "ARRAY",
							Description: "1-2 guiding hints.",
							Items:       &SchemaProperty{Type: "OBJECT", Properties: item("").Properties, Required: []string{"text"}},
						},
					},
					Required: []string{"stage_1"},
				}
			}
			decl.Parameters = &params
		}

		sysPrompt := BuildSystemPrompt("English", it.Level, "", "Kai", it.Scenario)
		if i := strings.Index(sysPrompt, "\nPedagogical Tool Rules (English Learning MVP):"); i >= 0 {
			sysPrompt = sysPrompt[:i]
		}
		sysPrompt += BuildFeedbackRulesV2()
		switch mode {
		case modeRequiredFull:
			sysPrompt += "\nAlways include suggestions (stage_1, stage_2, stage_3) on every turn."
		case modeRequiredStage1Only:
			sysPrompt += "\nAlways include suggestions.stage_1 (1-2 guiding hints) on every turn."
		}

		setup := BidiSetupMessage{Setup: SetupConfig{
			Model:             CanonicalModel,
			Tools:             tools,
			SystemInstruction: &SystemInstruction{Parts: []Part{{Text: sysPrompt}}},
			GenerationConfig:  &GenerationConfig{ResponseModalities: []string{"AUDIO"}},
		}}
		if err := conn.WriteJSON(setup); err != nil {
			return 0, false
		}
		if err := awaitSetup(ctx, conn); err != nil {
			return 0, false
		}

		start := time.Now()
		if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": it.Text}}); err != nil {
			return 0, false
		}

		var hasSugg bool
		var totalTokens int
		for {
			if ctx.Err() != nil {
				break
			}
			_, raw, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var f map[string]any
			if json.Unmarshal(raw, &f) != nil {
				continue
			}
			if um, ok := f["usageMetadata"].(map[string]any); ok {
				totalTokens = int(numOf(um["totalTokenCount"]))
			}
			if tc, ok := f["toolCall"].(map[string]any); ok {
				calls, _ := tc["functionCalls"].([]any)
				var resp []any
				for _, rc := range calls {
					m, ok := rc.(map[string]any)
					if !ok {
						continue
					}
					if name, _ := m["name"].(string); name == "report_learning_feedback" {
						args, _ := m["args"].(map[string]any)
						if s, ok := args["suggestions"].(map[string]any); ok && len(s) > 0 {
							hasSugg = true
						}
					}
					resp = append(resp, map[string]any{"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"}})
				}
				_ = conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
			}
			if sc, ok := f["serverContent"].(map[string]any); ok && sc["turnComplete"] == true {
				break
			}
		}
		limiter.record(totalTokens)
		lat := time.Since(start).Milliseconds()
		return lat, hasSugg
	}

	var optLats, reqLats, stage1Lats []int64
	optSuggCount, reqSuggCount, stage1SuggCount := 0, 0, 0

	t.Logf("Testing Optional vs Required (Full) vs Stage 1 Only suggestions on n=%d clean items...", len(cleanItems))
	for i, it := range cleanItems {
		// 1. Run optional
		latOpt, hasOpt := runSchemaTurn(it, modeOptional)
		if latOpt > 0 {
			optLats = append(optLats, latOpt)
			if hasOpt {
				optSuggCount++
			}
		}

		// 2. Run required (full: stage_1, stage_2, stage_3)
		latReq, hasReq := runSchemaTurn(it, modeRequiredFull)
		if latReq > 0 {
			reqLats = append(reqLats, latReq)
			if hasReq {
				reqSuggCount++
			}
		}

		// 3. Run stage_1 only required
		latS1, hasS1 := runSchemaTurn(it, modeRequiredStage1Only)
		if latS1 > 0 {
			stage1Lats = append(stage1Lats, latS1)
			if hasS1 {
				stage1SuggCount++
			}
		}

		t.Logf("[%2d/%d] ID=%-4s | Optional: %4dms (sugg=%v) | ReqFull: %4dms (sugg=%v) | ReqStage1: %4dms (sugg=%v)",
			i+1, len(cleanItems), it.ID, latOpt, hasOpt, latReq, hasReq, latS1, hasS1)
	}

	p50Opt := nearestRankP(optLats, 50)
	p95Opt := nearestRankP(optLats, 95)
	p50Req := nearestRankP(reqLats, 50)
	p95Req := nearestRankP(reqLats, 95)
	p50S1 := nearestRankP(stage1Lats, 50)
	p95S1 := nearestRankP(stage1Lats, 95)

	nOpt := len(optLats)
	nReq := len(reqLats)
	nS1 := len(stage1Lats)

	covOpt := float64(optSuggCount) / float64(nOpt) * 100
	covReq := float64(reqSuggCount) / float64(nReq) * 100
	covS1 := float64(stage1SuggCount) / float64(nS1) * 100

	t.Logf("\n=== SCAFFOLDING TRADE-OFF RESULTS (n=%d) ===", len(cleanItems))
	t.Logf("Optional (default): Coverage = %d/%d (%.1f%%) | p50 = %d ms | p95 = %d ms",
		optSuggCount, nOpt, covOpt, p50Opt, p95Opt)
	t.Logf("Required (Full):    Coverage = %d/%d (%.1f%%) | p50 = %d ms | p95 = %d ms",
		reqSuggCount, nReq, covReq, p50Req, p95Req)
	t.Logf("Stage 1 Required:   Coverage = %d/%d (%.1f%%) | p50 = %d ms | p95 = %d ms",
		stage1SuggCount, nS1, covS1, p50S1, p95S1)
	t.Logf("Latency penalty (ReqFull vs Optional):   p50: %+d ms (%+.1f%%) | p95: %+d ms (%+.1f%%)",
		p50Req-p50Opt, float64(p50Req-p50Opt)/float64(p50Opt)*100,
		p95Req-p95Opt, float64(p95Req-p95Opt)/float64(p95Opt)*100)
	t.Logf("Latency penalty (Stage 1 vs Optional):   p50: %+d ms (%+.1f%%) | p95: %+d ms (%+.1f%%)",
		p50S1-p50Opt, float64(p50S1-p50Opt)/float64(p50Opt)*100,
		p95S1-p95Opt, float64(p95S1-p95Opt)/float64(p95Opt)*100)
}
