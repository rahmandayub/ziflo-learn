//go:build liveeval

package gemini

// Full-corpus live policy comparison (item 2).
//
// Runs L1 once per item on corpus-combined.jsonl (117 items) at human-realistic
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
	"os"
	"path/filepath"
	"sort"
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
	admission := NewPerKeyLimiter(RateLimitConfig{})
	keyHash := KeyHash(apiKey)
	type l2rec struct {
		tokens  int
		latency int64
		alts    int
		err     bool
	}
	l2map := map[string]l2rec{}
	c := &Client{apiKey: apiKey, model: CanonicalModel, voiceName: "Aoede"}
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
		if !admission.WouldAdmitEnhancement(keyHash) {
			l2map[r.item.ID] = l2rec{err: true}
			t.Logf("[L2 %3d] %-4s dropped by admission", i+1, r.item.ID)
			continue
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
		l2map[r.item.ID] = l2rec{tokens: tok, latency: lat, alts: alts, err: enhRes.Err != nil}
		admission.Record(keyHash, EstimateEnhancementTokens, true)
		t.Logf("[L2 %3d] %-4s status=%-13s enhText=%q alts=%d tok=%d lat=%dms err=%v", i+1, r.item.ID, r.status, trunc(enhText, 40), alts, tok, lat, enhRes.Err != nil)
	}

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
	}
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
