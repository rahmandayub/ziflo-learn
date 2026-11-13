//go:build liveeval

package gemini

// Full-corpus live policy comparison (item 2).
//
// Runs L1 once per item on corpus-combined.jsonl (125 items) at human-realistic
// pacing (>=5s between turns, enforced via ZIFLO_EVAL_MIN_INTERVAL_MS=5000),
// then runs L2 live for every item where any policy would dispatch, using
// CorrectedFull when status=corrected (otherwise Original). All token figures
// come from usageMetadata totalTokenCount (never hardcoded). Time-to-alternatives
// is defined as user-turn-end (L1 start) to alternatives frame sent (L2 done),
// i.e. L1 latency + L2 latency when sequential.
//
// Policies: mismatch (shipped), corrected-or-correct, always, register-eligible
// (correct + not_applicable full utterances via ShouldEnhanceWithText).
// Production default (mismatch) is unchanged; this test only measures.
//
// Requires ZIFLO_LIVE_EVAL=1 and GEMINI_API_KEY (dotenv). Skips otherwise.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
)

func TestFullPolicyComparisonLive(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") == "" {
		t.Skip("skipping live policy comparison without ZIFLO_LIVE_EVAL=1")
	}
	_ = godotenv.Load("../../.env")
	_ = godotenv.Load()
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Skip("no GEMINI_API_KEY")
	}
	corpusPath := filepath.Join("..", "..", "..", "tools", "feedback-eval", "corpus-combined.jsonl")
	items, err := loadCorpus(corpusPath)
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	outDir, summary := liveRunSink(t,
		filepath.Join("..", "..", "..", "tools", "feedback-eval", "runs", "policy-full-live"),
		"Full-corpus policy comparison", corpusPath)
	if v := os.Getenv("ZIFLO_EVAL_LIMIT"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 && n < len(items) {
			items = items[:n]
		}
	}
	limiter := newRateLimiter(rateLimitFromEnv())
	t.Logf("full policy run: %d items, pacing %s, model %s", len(items), limiter.describe(), CanonicalModel)
	l1client := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	l1client.SetFeedbackProfile(FeedbackProfileV2)

	type l1rec struct {
		item      evalItem
		payload   map[string]any
		status    string
		text      string
		l1Tokens  int
		l1Latency int64
		res       evalResult
	}
	l1s := make([]l1rec, 0, len(items))
	for i, it := range items {
		limiter.wait()
		perItem := l1client.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		start := time.Now()
		res := runOneTurn(apiKey, CanonicalModel, perItem, it)
		lat := time.Since(start).Milliseconds()
		var payload map[string]any
		if res.ToolCalled && res.Raw != "" {
			_ = json.Unmarshal([]byte(res.Raw), &payload)
		}
		status := ""
		if payload != nil {
			if s, ok := payload["status"].(string); ok {
				status = s
			}
		}
		limiter.record(res.TotalTokens)
		l1s = append(l1s, l1rec{item: it, payload: payload, status: status, text: it.Text, l1Tokens: res.TotalTokens, l1Latency: lat, res: res})
		t.Logf("[L1 %3d/%d] %-4s status=%-13s tok=%4d lat=%4dms", i+1, len(items), it.ID, status, res.TotalTokens, lat)
	}

	// L2: run live once per item where any policy dispatches.
	// For corrected, enhance CorrectedFull; otherwise Original.
	type l2rec struct {
		tokens           int
		latency          int64
		alts             int
		err              bool
		enh              *Enhancement
		errText          string
		validatorFailure bool
		validatorRule    string
	}
	// Measurement run: the production per-key admission gate is deliberately
	// bypassed so every item gets one L2 call. Real sessions drop enhancements
	// under the v2 budget, so coverage below is an upper bound, not the
	// user-visible rate. This caveat is also written into summary.md.
	l2map := map[string]l2rec{}
	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
	// Without this the layer-2 call returns ErrEnhancementDisabled and every
	// "alternative" measurement is silently zero.
	c.SetFeedbackProfile(FeedbackProfileV2)
	for i, r := range l1s {
		// Determine if any policy dispatches (using live status + text).
		anyDisp := ShouldEnhanceWithText(EnhancementMismatch, r.status, "") ||
			(r.status == "correct" || r.status == "corrected") ||
			true || // always dispatches all (including not_applicable)
			ShouldEnhanceWithText(EnhancementRegisterEligible, r.status, r.text)
		if !anyDisp {
			continue
		}
		// Choose text: CorrectedFull for corrected (from L1 payload), else Original.
		enhText := r.text
		if r.status == "corrected" && r.payload != nil {
			if cf, ok := r.payload["corrected_full"].(string); ok && cf != "" {
				enhText = cf
			} else if cf2, ok := r.payload["correctedFull"].(string); ok && cf2 != "" {
				enhText = cf2
			}
		}
		limiter.wait()
		start := time.Now()
		enhRes := c.AnalyzeEnhancement(context.Background(), EnhancementRequest{
			Text: enhText, Scenario: r.item.Scenario, Formality: r.item.Formality,
			Level: r.item.Level, CorrectionStatus: r.status,
		})
		lat := enhRes.LatencyMS
		if lat == 0 {
			lat = time.Since(start).Milliseconds()
		}
		tok := enhRes.TotalTokens
		// TotalTokens is usageMetadata totalTokenCount; 0 if unknown (never synthesized).
		alts := 0
		if enhRes.Enhancement != nil {
			alts = len(enhRes.Enhancement.Alternatives)
		}
		errText := ""
		if enhRes.Err != nil {
			errText = enhRes.Err.Error()
		}
		l2map[r.item.ID] = l2rec{tokens: tok, latency: lat, alts: alts, err: enhRes.Err != nil,
			enh: enhRes.Enhancement, errText: errText,
			validatorFailure: enhRes.ValidatorFailure, validatorRule: string(enhRes.ValidatorRule)}
		t.Logf("[L2 %3d] %-4s status=%-13s enhText=%q alts=%d tok=%d lat=%dms err=%v", i+1, r.item.ID, r.status, trunc(enhText, 40), alts, tok, lat, enhRes.Err != nil)
	}

	// Persist the run before summarising, so a failure in the policy loop still
	// leaves the raw rows on disk.
	rows := make([]map[string]any, 0, len(l1s))
	for _, r := range l1s {
		l2 := l2map[r.item.ID]
		var alts []EnhancementAlternative
		naturalness := 0.0
		detectedReg, expectedReg := "", ""
		registerMatch := false
		hasNaturalness := false
		if l2.enh != nil {
			alts = l2.enh.Alternatives
			naturalness = l2.enh.NaturalnessScore
			detectedReg = l2.enh.DetectedRegister
			expectedReg = l2.enh.ExpectedRegister
			registerMatch = l2.enh.RegisterMatch
			hasNaturalness = true
		}
		rows = append(rows, map[string]any{
			"id": r.item.ID, "text": r.item.Text, "level": r.item.Level,
			"scenario": r.item.Scenario, "formality": r.item.Formality,
			"status": r.status, "tool_called": r.res.ToolCalled,
			"stop_reason":    r.res.StopReason,
			"reported_spans": reportedSpans(r.res.Args),
			"latency_ms":     r.l1Latency, "total_tokens": r.l1Tokens,
			"enhancement_latency_ms": l2.latency,
			"alternatives":           alts, "has_naturalness": hasNaturalness,
			"naturalness_score": naturalness,
			"detected_register": detectedReg, "expected_register": expectedReg,
			"register_match":    registerMatch,
			"validator_failure": l2.validatorFailure,
			"validator_rule":    l2.validatorRule,
			"enhancement_error": l2.errText,
			"payload":           r.res.Raw,
		})
	}
	writeLiveRows(t, outDir, rows)

	summary.WriteString("- measurement: enhancement admission bypassed; coverage/latency are upper bounds, not production rates\n\n")
	policies := []EnhancementTrigger{EnhancementMismatch, EnhancementCorrectedOrCorrect, EnhancementAlways, EnhancementRegisterEligible}
	for _, pol := range policies {
		dispatched := 0
		var lats []int64
		totalTok := 0
		for _, r := range l1s {
			turnTok := r.l1Tokens
			var should bool
			switch pol {
			case EnhancementMismatch:
				should = ShouldEnhanceWithText(EnhancementMismatch, r.status, r.text)
			case EnhancementCorrectedOrCorrect:
				should = r.status == "correct" || r.status == "corrected"
			case EnhancementAlways:
				// always dispatches every fired turn (including not_applicable), but never for no-call
				should = r.res.ToolCalled
			case EnhancementRegisterEligible:
				should = ShouldEnhanceWithText(EnhancementRegisterEligible, r.status, r.text)
			}
			if should {
				dispatched++
				if l2, ok := l2map[r.item.ID]; ok && !l2.err {
					turnTok += l2.tokens
					if l2.latency > 0 {
						// time-to-alternatives: L1 + L2 (sequential harness)
						lats = append(lats, r.l1Latency+l2.latency)
					}
				}
			}
			totalTok += turnTok
		}
		sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
		p50, p95 := int64(0), int64(0)
		if len(lats) > 0 {
			p50 = lats[len(lats)/2]
			if len(lats) >= 20 {
				p95 = lats[int(float64(len(lats)-1)*0.95+0.5)]
			}
		}
		t.Logf("=== POLICY %s: dispatched %d/%d (%.1f%%) meanTok %.1f p50 %d p95 %d (n=%d) ===",
			pol, dispatched, len(l1s), float64(dispatched)/float64(len(l1s))*100,
			float64(totalTok)/float64(len(l1s)), p50, p95, len(lats))
		summary.WriteString(fmt.Sprintf(
			"- POLICY %s: dispatched %d/%d (%.1f%%), meanTok %.1f, p50 %dms, p95 %dms (n=%d)\n",
			pol, dispatched, len(l1s), float64(dispatched)/float64(len(l1s))*100,
			float64(totalTok)/float64(len(l1s)), p50, p95, len(lats)))
	}
	writeLiveSummary(t, outDir, summary)
}

// reportedSpans flattens the L1 error list into the "original->corrected"
// shape every eval script reads.
func reportedSpans(args map[string]any) []string {
	errs, _ := args["errors"].([]any)
	out := make([]string, 0, len(errs))
	for _, e := range errs {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		orig := strings.TrimSpace(spanOf(m, "original", "span_original"))
		corr := strings.TrimSpace(spanOf(m, "corrected", "span_corrected"))
		// Same rules as score(): an empty or identical "correction" is not
		// a reported span, and metrics.py must not see one.
		if orig == "" || strings.EqualFold(orig, corr) {
			continue
		}
		out = append(out, orig+"->"+corr)
	}
	return out
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
