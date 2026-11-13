//go:build liveeval

package gemini

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/joho/godotenv"
)

func TestPairedInterleavedLatency(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping live paired latency measurement without ZIFLO_LIVE_EVAL=1")
	}
	_ = godotenv.Load("../../.env")
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY not set")
	}

	corpusPath := "../../../tools/feedback-eval/corpus.jsonl"
	items, err := loadCorpus(corpusPath)
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	if v := os.Getenv("ZIFLO_EVAL_LIMIT"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 && n < len(items) {
			items = items[:n]
		}
	}
	if len(items) > 60 {
		items = items[:60]
	}
	outDir, summary := liveRunSink(t,
		filepath.Join("..", "..", "..", "tools", "feedback-eval", "runs", "paired-latency"),
		"Paired interleaved v1/v2 latency", corpusPath)

	cV1 := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	cV2 := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	cV2.SetFeedbackProfile(FeedbackProfileV2)

	limiter := newRateLimiter(rateLimitFromEnv())

	var v1Latencies, v2Latencies, v2NoScaffoldLatencies []int64

	type sampleInfo struct {
		id        string
		textLen   int
		errCount  int
		latV1     int64
		latV2     int64
		latV2NoS  int64
		status    string
		spans     []string
		toolFired bool
		tokV1     int
		tokV2     int
	}
	var details []sampleInfo

	t.Logf("Running paired interleaved latency measurement (n=%d items) on %s over Live WebSocket...", len(items), CanonicalModel)

	for i, it := range items {
		// 1. Run V1
		limiter.wait()
		setupV1 := cV1.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		resV1 := runOneTurn(apiKey, CanonicalModel, setupV1, it)
		limiter.record(resV1.TotalTokens)

		// 2. Run V2 (Correction-only with scaffolding)
		limiter.wait()
		setupV2 := cV2.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		resV2 := runOneTurn(apiKey, CanonicalModel, setupV2, it)
		limiter.record(resV2.TotalTokens)

		// 3. Run V2 without scaffolding (attribution test on first 25 items)
		var latNoS int64
		if i < 25 {
			limiter.wait()
			// Build V2 setup but strip suggestions schema and prompt rule
			setupNoS := cV2.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
			// Strip suggestions property from tool declaration
			if len(setupNoS.Setup.Tools) > 0 && len(setupNoS.Setup.Tools[0].FunctionDeclarations) > 0 {
				delete(setupNoS.Setup.Tools[0].FunctionDeclarations[0].Parameters.Properties, "suggestions")
			}
			resNoS := runOneTurn(apiKey, CanonicalModel, setupNoS, it)
			limiter.record(resNoS.TotalTokens)
			if resNoS.ToolCalled {
				latNoS = resNoS.LatencyMS
				v2NoScaffoldLatencies = append(v2NoScaffoldLatencies, latNoS)
			}
		}

		if resV1.ToolCalled {
			v1Latencies = append(v1Latencies, resV1.LatencyMS)
		}
		if resV2.ToolCalled {
			v2Latencies = append(v2Latencies, resV2.LatencyMS)
		}

		status, _ := resV2.Args["status"].(string)
		info := sampleInfo{
			id:        it.ID,
			textLen:   len(it.Text),
			errCount:  resV2.ErrorCount,
			latV1:     resV1.LatencyMS,
			latV2:     resV2.LatencyMS,
			latV2NoS:  latNoS,
			status:    status,
			spans:     reportedSpans(resV2.Args),
			toolFired: resV2.ToolCalled,
			tokV1:     resV1.TotalTokens,
			tokV2:     resV2.TotalTokens,
		}
		details = append(details, info)

		t.Logf("[%2d/%d] ID=%s text_len=%d errs=%d | v1=%dms v2=%dms v2_no_scaffold=%dms",
			i+1, len(items), it.ID, len(it.Text), resV2.ErrorCount, resV1.LatencyMS, resV2.LatencyMS, latNoS)
	}

	// Persist the paired rows so the latency and detection figures can be
	// recomputed later without re-spending quota.
	rows := make([]map[string]any, 0, len(details))
	for _, d := range details {
		rows = append(rows, map[string]any{
			"id": d.id, "level": levelByID(items, d.id), "scenario": scenarioByID(items, d.id),
			"status": d.status, "tool_called": d.toolFired,
			"reported_spans": d.spans, "latency_ms": d.latV2,
			"v1_latency_ms": d.latV1, "v2_no_scaffold_latency_ms": d.latV2NoS,
			"v1_total_tokens": d.tokV1, "total_tokens": d.tokV2,
			"error_count": d.errCount,
		})
	}
	writeLiveRows(t, outDir, rows)

	p50V1 := nearestRankP(v1Latencies, 50)
	p95V1 := nearestRankP(v1Latencies, 95)
	p50V2 := nearestRankP(v2Latencies, 50)
	p95V2 := nearestRankP(v2Latencies, 95)

	gateRatio := float64(p95V2-p95V1) / float64(p95V1) * 100.0

	t.Logf("\n=================== PAIRED LATENCY RESULTS (n=%d) ===================", len(v1Latencies))
	t.Logf("Transport: WebSocket Live API (BidiGenerateContent) | Model: %s", CanonicalModel)
	t.Logf("v1:                 p50 = %4d ms | p95 = %4d ms (n=%d)", p50V1, p95V1, len(v1Latencies))
	t.Logf("v2-correction-only: p50 = %4d ms | p95 = %4d ms (n=%d)", p50V2, p95V2, len(v2Latencies))
	t.Logf("p95 difference:     %+5.1f%% (Gate: <= +10%%)", gateRatio)
	if gateRatio <= 10.0 {
		t.Logf("GATE PASS: p95 difference (%.1f%%) <= 10%%", gateRatio)
	} else {
		t.Logf("GATE FAIL: p95 difference (%.1f%%) > 10%%", gateRatio)
	}

	summary.WriteString(fmt.Sprintf("- v1: p50 %dms p95 %dms (n=%d)\n", p50V1, p95V1, len(v1Latencies)))
	summary.WriteString(fmt.Sprintf("- v2: p50 %dms p95 %dms (n=%d)\n", p50V2, p95V2, len(v2Latencies)))
	summary.WriteString(fmt.Sprintf("- p95 difference: %+.1f%% (gate <= +10%%)\n", gateRatio))
	writeLiveSummary(t, outDir, summary)

	if len(v2NoScaffoldLatencies) >= 20 {
		p50NoS := nearestRankP(v2NoScaffoldLatencies, 50)
		p95NoS := nearestRankP(v2NoScaffoldLatencies, 95)
		t.Logf("v2-no-scaffolding:  p50 = %4d ms | p95 = %4d ms (n=%d)", p50NoS, p95NoS, len(v2NoScaffoldLatencies))
	}

	// Attribution: Latency vs Number of Errors
	var latZeroErr, latOneErr, latMultiErr []int64
	for _, d := range details {
		if d.latV2 > 0 {
			switch d.errCount {
			case 0:
				latZeroErr = append(latZeroErr, d.latV2)
			case 1:
				latOneErr = append(latOneErr, d.latV2)
			default:
				latMultiErr = append(latMultiErr, d.latV2)
			}
		}
	}
	t.Logf("\n--- ATTRIBUTION: Latency vs Error Count (v2) ---")
	if len(latZeroErr) >= 5 {
		t.Logf("0 errors (n=%d): p50 = %d ms, mean = %.0f ms", len(latZeroErr), nearestRankP(latZeroErr, 50), mean(latZeroErr))
	}
	if len(latOneErr) >= 5 {
		t.Logf("1 error  (n=%d): p50 = %d ms, mean = %.0f ms", len(latOneErr), nearestRankP(latOneErr, 50), mean(latOneErr))
	}
	if len(latMultiErr) >= 5 {
		t.Logf("2+ errors (n=%d): p50 = %d ms, mean = %.0f ms", len(latMultiErr), nearestRankP(latMultiErr, 50), mean(latMultiErr))
	}

	// Attribution: Latency vs Sentence Length
	var shortLen, medLen, longLen []int64
	for _, d := range details {
		if d.latV2 > 0 {
			if d.textLen < 30 {
				shortLen = append(shortLen, d.latV2)
			} else if d.textLen < 50 {
				medLen = append(medLen, d.latV2)
			} else {
				longLen = append(longLen, d.latV2)
			}
		}
	}
	t.Logf("\n--- ATTRIBUTION: Latency vs Sentence Length (v2) ---")
	if len(shortLen) >= 5 {
		t.Logf("<30 chars (n=%d): p50 = %d ms, mean = %.0f ms", len(shortLen), nearestRankP(shortLen, 50), mean(shortLen))
	}
	if len(medLen) >= 5 {
		t.Logf("30-50 chars (n=%d): p50 = %d ms, mean = %.0f ms", len(medLen), nearestRankP(medLen, 50), mean(medLen))
	}
	if len(longLen) >= 5 {
		t.Logf(">50 chars (n=%d): p50 = %d ms, mean = %.0f ms", len(longLen), nearestRankP(longLen, 50), mean(longLen))
	}
}

func levelByID(items []evalItem, id string) string {
	for _, it := range items {
		if it.ID == id {
			return it.Level
		}
	}
	return ""
}

func scenarioByID(items []evalItem, id string) string {
	for _, it := range items {
		if it.ID == id {
			return it.Scenario
		}
	}
	return ""
}

func mean(vals []int64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sum := int64(0)
	for _, v := range vals {
		sum += v
	}
	return float64(sum) / float64(len(vals))
}

func buildSlimmedToolsV2(c *Client) []Tool {
	tools := c.buildToolsV2()
	if len(tools) > 0 && len(tools[0].FunctionDeclarations) > 0 {
		decl := &tools[0].FunctionDeclarations[0]
		if errProp, ok := decl.Parameters.Properties["errors"]; ok && errProp.Items != nil {
			props := map[string]SchemaProperty{
				"original":  errProp.Items.Properties["original"],
				"corrected": errProp.Items.Properties["corrected"],
				"category":  errProp.Items.Properties["category"],
			}
			errProp.Items.Properties = props
			errProp.Items.Required = []string{"original", "corrected", "category"}
			decl.Parameters.Properties["errors"] = errProp
		}
	}
	return tools
}

func TestSchemaSlimmingPairedLatency(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("skipping live schema slimming measurement without ZIFLO_LIVE_EVAL=1")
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
	// Run on 25 items to test the hypothesis: does dropping fields (confidence,
	// likely_stt_error, severity, why_wrong, rule) reduce Layer 1 latency?
	limit := 25
	if len(items) > limit {
		items = items[:limit]
	}

	cV1 := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	cV2 := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	cV2.SetFeedbackProfile(FeedbackProfileV2)

	limiter := newRateLimiter(rateLimitFromEnv())

	var latV1, latV2Current, latV2Slimmed []int64

	t.Logf("Running schema slimming paired latency test (n=%d) on %s...", len(items), CanonicalModel)

	for i, it := range items {
		// 1. Run V1
		limiter.wait()
		setupV1 := cV1.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		resV1 := runOneTurn(apiKey, CanonicalModel, setupV1, it)
		limiter.record(resV1.TotalTokens)

		// 2. Run V2 Current (full schema: severity, why_wrong, rule, confidence, likely_stt_error)
		limiter.wait()
		setupV2 := cV2.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		resV2 := runOneTurn(apiKey, CanonicalModel, setupV2, it)
		limiter.record(resV2.TotalTokens)

		// 3. Run V2 Slimmed (dropped: severity, why_wrong, rule, confidence, likely_stt_error)
		limiter.wait()
		setupV2Slim := cV2.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		setupV2Slim.Setup.Tools = buildSlimmedToolsV2(cV2)
		resV2Slim := runOneTurn(apiKey, CanonicalModel, setupV2Slim, it)
		limiter.record(resV2Slim.TotalTokens)

		if resV1.ToolCalled {
			latV1 = append(latV1, resV1.LatencyMS)
		}
		if resV2.ToolCalled {
			latV2Current = append(latV2Current, resV2.LatencyMS)
		}
		if resV2Slim.ToolCalled {
			latV2Slimmed = append(latV2Slimmed, resV2Slim.LatencyMS)
		}

		t.Logf("[%2d/%d] ID=%-4s | v1=%4dms | v2_current=%4dms | v2_slimmed=%4dms",
			i+1, len(items), it.ID, resV1.LatencyMS, resV2.LatencyMS, resV2Slim.LatencyMS)
	}

	p50V1 := nearestRankP(latV1, 50)
	p95V1 := nearestRankP(latV1, 95)
	p50V2 := nearestRankP(latV2Current, 50)
	p95V2 := nearestRankP(latV2Current, 95)
	p50Slim := nearestRankP(latV2Slimmed, 50)
	p95Slim := nearestRankP(latV2Slimmed, 95)

	t.Logf("\n=================== SCHEMA SLIMMING LATENCY RESULTS (n=%d) ===================", len(latV1))
	t.Logf("v1 (monolith):        p50 = %4d ms | p95 = %4d ms (n=%d)", p50V1, p95V1, len(latV1))
	t.Logf("v2 current (L1 full): p50 = %4d ms | p95 = %4d ms (n=%d)", p50V2, p95V2, len(latV2Current))
	t.Logf("v2 slimmed (L1 slim): p50 = %4d ms | p95 = %4d ms (n=%d)", p50Slim, p95Slim, len(latV2Slimmed))
	t.Logf("Delta v2_current vs v1: p95 = %+5.1f%%", float64(p95V2-p95V1)/float64(p95V1)*100.0)
	t.Logf("Delta v2_slimmed vs v1: p95 = %+5.1f%%", float64(p95Slim-p95V1)/float64(p95V1)*100.0)
	t.Logf("Delta v2_slimmed vs v2_current: p95 = %+5.1f%%, p50 = %+5.1f%%",
		float64(p95Slim-p95V2)/float64(p95V2)*100.0, float64(p50Slim-p50V2)/float64(p50V2)*100.0)
}
