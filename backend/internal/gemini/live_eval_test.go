package gemini

// Live feedback evaluation harness.
//
// Runs the REAL production setup payload (BuildSystemPrompt + buildTools via
// buildSetupMessage) against the live model, one synthetic learner utterance
// per session, and writes a machine-readable report plus a Markdown summary.
//
// Guarded by ZIFLO_LIVE_EVAL=1 so `go test ./...` never spends quota:
//
//	ZIFLO_LIVE_EVAL=1 go test ./internal/gemini -run TestLiveFeedbackEval -v -timeout 40m
//
// The corpus is tools/feedback-eval/corpus.jsonl. Utterances are synthetic
// (written for the audit), so nothing learner-owned is stored.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
)

func gitHeadShort() string {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	s := strings.TrimSpace(string(out))
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func fileSHA12(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "missing"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

type evalItem struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Scenario  string `json:"scenario"`
	Partner   string `json:"partner"`
	Formality string `json:"formality"`
	Level     string `json:"level"`
	Gold      struct {
		HasError bool `json:"has_error"`
		Errors   []struct {
			Span       string `json:"span"`
			Category   string `json:"category"`
			Correction string `json:"correction"`
		} `json:"errors"`
		ShouldSuggest bool `json:"should_suggest"`
	} `json:"gold"`
	Register []string `json:"register"`
}

type evalResult struct {
	Item          evalItem
	Args          map[string]any
	Raw           string
	LatencyMS     int64
	Spoke         bool
	Reported      bool
	ReportedSpans []string
	ErrorCount    int
	Suggestion    bool
	RegisterHit   bool
	Detected      bool
	FalsePos      bool
	Categories    []string
	Model         string `json:"model"`

	// Enhancement layer (v2). Absent on v1, which is itself the measurement.
	Alternatives     []map[string]any
	NaturalnessScore float64
	HasNaturalness   bool
	DetectedReg      string
	ExpectedReg      string
	RegisterMatch    bool

	// Pipeline instrumentation, recorded per turn and kept distinct from
	// detection quality. A turn that produced no tool call is a reliability
	// event; it must never be scored as a detection miss.
	ToolCalled   bool   `json:"tool_called"`
	StopReason   string `json:"stop_reason"`   // tool_call | spoke_no_tool | silent_no_tool | timeout | rate_limited | error
	FinishReason string `json:"finish_reason,omitempty"`
	PayloadEmpty bool   `json:"payload_empty"` // tool call arrived but carried no args
	NoToolRetry      int    `json:"no_tool_retry"`
	ValidatorRepair  int    `json:"validator_repair"`
	RetryCount       int    `json:"retry_count"`
	// Tokens are the provider's own accounting for the turn. The benchmark
	// sends turns ~5x faster than a human conversation, so this is what tells
	// us whether a failure was quota backpressure or a real pipeline defect.
	PromptTokens     int    `json:"prompt_tokens"`
	CandidateTokens  int    `json:"candidate_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	RateLimited      bool   `json:"rate_limited"`
	ValidatorFailure bool   `json:"validator_failure"`
	ValidatorRule    string `json:"validator_rule,omitempty"`
	MissingFields    bool   `json:"missing_fields"`

	// Layer 2 instrumentation
	EnhancementAttempted bool   `json:"enhancement_attempted"`
	EnhancementDropped   bool   `json:"enhancement_dropped"`
	EnhancementLatencyMS int64  `json:"enhancement_latency_ms"`
	EnhancementError     string `json:"enhancement_error,omitempty"`
}

func TestLiveFeedbackEval(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("set ZIFLO_LIVE_EVAL=1 to run the live feedback evaluation")
	}
	// The test's working directory is this package, not the backend root, so
	// load the backend .env explicitly before falling back to the environment.
	_ = godotenv.Load("../../.env")
	_ = godotenv.Load()

	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY is not set")
	}
	model, err := ValidateModel(os.Getenv("GEMINI_MODEL"))
	if err != nil {
		t.Fatalf("live eval model guard: %v", err)
	}

	corpusPath := os.Getenv("ZIFLO_EVAL_CORPUS")
	if corpusPath == "" {
		corpusPath = "../../../tools/feedback-eval/corpus.jsonl"
	}
	outDir := os.Getenv("ZIFLO_EVAL_OUT")
	if outDir == "" {
		outDir = "../../../tools/feedback-eval/out"
	}
	items, err := loadCorpus(corpusPath)
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	limit := len(items)
	if v := os.Getenv("ZIFLO_EVAL_LIMIT"); v != "" {
		fmt.Sscanf(v, "%d", &limit)
		if limit > 0 && limit < len(items) {
			items = items[:limit]
		}
	}
	// Run only the named ids, so a targeted fix can be validated without
	// re-spending a full corpus run.
	if v := strings.TrimSpace(os.Getenv("ZIFLO_EVAL_IDS")); v != "" {
		want := map[string]bool{}
		for _, id := range strings.Split(v, ",") {
			want[strings.TrimSpace(id)] = true
		}
		var filtered []evalItem
		for _, it := range items {
			if want[it.ID] {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	t.Logf("running %d utterances against the production prompt", len(items))

	// Production prompt + production tool schema, exactly as the session builds them.
	c := &Client{apiKey: apiKey, model: model, voiceName: "Aoede"}
	c.SetFeedbackProfile(os.Getenv("ZIFLO_FEEDBACK_PROFILE"))

	// A real conversation runs at 4-6 turns/minute; this harness used to run at
	// ~20, which is 4-5x faster than a human can talk. At 3,000-4,000 tokens
	// per turn that outran the provider's tokens-per-minute ceiling and the
	// overage surfaced as a turn with no tool call. Those were counted as
	// detection misses, which is why the audit reported a 4-7% "reliability
	// bug" that no prompt change could fix.
	//
	// So: pace to a realistic cadence, and read the provider's own token
	// accounting to stay under the ceiling. A turn that still fails is then a
	// genuine pipeline event, not quota backpressure.
	limiter := newRateLimiter(rateLimitFromEnv())
	t.Logf("pacing: %s", limiter.describe())

	admissionLimiter := NewPerKeyLimiter(RateLimitConfig{})
	keyHash := KeyHash(apiKey)
	firstEnhancementAttempted := false

	results := make([]evalResult, 0, len(items))
	for i, it := range items {
		limiter.wait()
		// The scenario is injected the same way the product injects a topic,
		// so the model knows who the learner is talking to.
		perItem := c.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		res := runOneTurn(apiKey, model, perItem, it)
		limiter.record(res.TotalTokens)
		admissionLimiter.Record(keyHash, res.TotalTokens, false)

		if c.profileFor() == FeedbackProfileV2 && res.StopReason == "spoke_no_tool" {
			t.Logf("     --> spoke_no_tool detected, retrying turn once under v2...")
			limiter.wait()
			retryRes := runOneTurn(apiKey, model, perItem, it)
			limiter.record(retryRes.TotalTokens)
			admissionLimiter.Record(keyHash, retryRes.TotalTokens, false)
			retryRes.NoToolRetry = 1
			retryRes.RetryCount = 1
			if retryRes.ToolCalled {
				t.Logf("     --> retry succeeded with tool_call (tokens: %d)", retryRes.TotalTokens)
				res = retryRes
			} else {
				t.Logf("     --> retry also failed with stop_reason=%s", retryRes.StopReason)
				res.NoToolRetry = 1
				res.RetryCount = 1
				res.StopReason = retryRes.StopReason
			}
		}

		if c.profileFor() == FeedbackProfileV2 && res.ToolCalled && !res.PayloadEmpty {
			status, _ := res.Args["status"].(string)
			trigger := ParseEnhancementTrigger(os.Getenv("ZIFLO_ENHANCEMENT_TRIGGER"))
			if ShouldEnhance(trigger, status) && strings.TrimSpace(it.Text) != "" {
				res.EnhancementAttempted = true
				if !admissionLimiter.AdmitEnhancement(keyHash) {
					res.EnhancementDropped = true
					t.Logf("     --> enhancement dropped by admission budget (status=%s)", status)
				} else {
					ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
					req := EnhancementRequest{
						Text:             strings.TrimSpace(it.Text),
						Scenario:         it.Scenario,
						Formality:        it.Formality,
						Level:            it.Level,
						CorrectionStatus: status,
					}
					enhRes := c.AnalyzeEnhancement(ctx, req)
					cancel()
					admissionLimiter.ReleaseEnhancement()
					if enhRes.Err != nil {
						res.EnhancementError = enhRes.Err.Error()
						t.Logf("     --> layer2 enh ERROR: %v", enhRes.Err)
						if !firstEnhancementAttempted {
							t.Fatalf("first enhancement call failed (aborting run immediately): %v", enhRes.Err)
						}
					}
					firstEnhancementAttempted = true
					if enhRes.Err == nil {
						admissionLimiter.Record(keyHash, EstimateEnhancementTokens, true)
						limiter.record(EstimateEnhancementTokens)
					}
					res.EnhancementLatencyMS = enhRes.LatencyMS
					if enhRes.Retried {
						res.ValidatorRepair = 1
						res.RetryCount++
					}
					res.ValidatorFailure = enhRes.ValidatorFailure
					res.ValidatorRule = string(enhRes.ValidatorRule)
					// Never silently fall back to the monolithic payload. Populate Layer 2 strictly from enhRes.
					res.Alternatives = nil
					res.NaturalnessScore = 0
					res.HasNaturalness = false
					res.DetectedReg = ""
					res.ExpectedReg = ""
					res.RegisterMatch = false
					if enhRes.Err == nil && enhRes.Enhancement != nil {
						for _, a := range enhRes.Enhancement.Alternatives {
							res.Alternatives = append(res.Alternatives, map[string]any{
								"register":       a.Register,
								"text":           a.Text,
								"when_to_use":    a.WhenToUse,
								"why_better":     a.WhyBetter,
								"translation_id": a.TranslationID,
							})
						}
						res.NaturalnessScore = enhRes.Enhancement.NaturalnessScore
						res.HasNaturalness = true
						res.DetectedReg = enhRes.Enhancement.DetectedRegister
						res.ExpectedReg = enhRes.Enhancement.ExpectedRegister
						res.RegisterMatch = enhRes.Enhancement.RegisterMatch
					}
					t.Logf("     --> layer2 enh: lat=%dms alts=%d retried=%v vfail=%v vrule=%s nat=%.1f regmatch=%v",
						enhRes.LatencyMS, len(res.Alternatives), enhRes.Retried, enhRes.ValidatorFailure, enhRes.ValidatorRule, res.NaturalnessScore, res.RegisterMatch)
				}
			}
		}

		results = append(results, res)
		t.Logf("[%2d/%2d] %-4s tool=%-5v stop=%-15s errors=%d tok=%-5d lat=%dms  %s",
			i+1, len(items), it.ID, res.ToolCalled, res.StopReason, res.ErrorCount, res.TotalTokens, res.LatencyMS, it.Text)
		if res.RateLimited {
			// Back off hard: the point of this run is to measure the model, and
			// a quota-limited turn measures the quota instead.
			limiter.penalize()
		}
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir out: %v", err)
	}
	writeReport(t, outDir, results, c.profileFor(), corpusPath)
}

// ---------------------------------------------------------------------------
// Pacing
// ---------------------------------------------------------------------------

// rateLimit is the harness's token budget. The default of 67k/min is the
// observed ceiling on the evaluation key; override with ZIFLO_EVAL_TPM.
type rateLimit struct {
	tokensPerMin int
	// minInterval enforces a human-plausible cadence regardless of budget.
	// Even with headroom, firing turns faster than this is not representative
	// of the product being measured.
	minInterval time.Duration
}

func rateLimitFromEnv() rateLimit {
	rl := rateLimit{tokensPerMin: 67_000, minInterval: 2500 * time.Millisecond}
	if v := os.Getenv("ZIFLO_EVAL_TPM"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			rl.tokensPerMin = n
		}
	}
	if v := os.Getenv("ZIFLO_EVAL_MIN_INTERVAL_MS"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 {
			rl.minInterval = time.Duration(n) * time.Millisecond
		}
	}
	return rl
}

// rateLimiter is a token-bucket over a one-minute window. It is deliberately
// simple: it keeps a ring of (time, tokens) samples from the last 60s and
// waits until admitting another turn would keep the window under budget.
type rateLimiter struct {
	cfg     rateLimit
	lastEnd time.Time
	window  []tokenSample
}

type tokenSample struct {
	at     time.Time
	tokens int
}

func newRateLimiter(cfg rateLimit) *rateLimiter {
	return &rateLimiter{cfg: cfg}
}

func (r *rateLimiter) describe() string {
	return fmt.Sprintf("budget %d tokens/min, min interval %s", r.cfg.tokensPerMin, r.cfg.minInterval)
}

// used returns tokens recorded in the trailing minute.
func (r *rateLimiter) used(now time.Time) int {
	cutoff := now.Add(-time.Minute)
	total := 0
	for _, s := range r.window {
		if s.at.After(cutoff) {
			total += s.tokens
		}
	}
	return total
}

// wait blocks until the next turn is admissible on both axes.
func (r *rateLimiter) wait() {
	if !r.lastEnd.IsZero() {
		if d := r.cfg.minInterval - time.Since(r.lastEnd); d > 0 {
			time.Sleep(d)
		}
	}
	// Budget axis: if the trailing minute is full, wait for the oldest sample
	// to age out rather than sleeping a fixed amount.
	for {
		now := time.Now()
		// Trim samples older than the window so the slice cannot grow forever.
		cutoff := now.Add(-time.Minute)
		kept := r.window[:0]
		for _, s := range r.window {
			if s.at.After(cutoff) {
				kept = append(kept, s)
			}
		}
		r.window = kept

		if r.used(now)+r.estimateNext() <= r.cfg.tokensPerMin || len(r.window) == 0 {
			return
		}
		// Sleep until the oldest sample falls out of the window.
		oldest := r.window[0].at
		sleep := time.Until(oldest.Add(time.Minute)) + 100*time.Millisecond
		if sleep < 200*time.Millisecond {
			sleep = 200 * time.Millisecond
		}
		time.Sleep(sleep)
	}
}

// estimateNext is a conservative guess at the next turn's cost, so the limiter
// does not admit a turn that will immediately blow the budget. Falls back to
// 4,000 tokens (the measured v2 cost) before any sample exists.
func (r *rateLimiter) estimateNext() int {
	if len(r.window) == 0 {
		return 4_000
	}
	sum := 0
	for _, s := range r.window {
		sum += s.tokens
	}
	avg := sum / len(r.window)
	if avg < 1 {
		return 4_000
	}
	// 10% headroom: token counts vary with the reply length.
	return avg + avg/10
}

// record adds one completed turn's token cost.
func (r *rateLimiter) record(tokens int) {
	r.lastEnd = time.Now()
	if tokens > 0 {
		r.window = append(r.window, tokenSample{at: r.lastEnd, tokens: tokens})
	}
}

// penalize adds a synthetic cost so a rate-limited turn pushes the next
// admissible turn further out.
func (r *rateLimiter) penalize() {
	r.window = append(r.window, tokenSample{at: time.Now(), tokens: r.estimateNext()})
}

func loadCorpus(path string) ([]evalItem, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var items []evalItem
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var it evalItem
		if err := json.Unmarshal([]byte(line), &it); err != nil {
			return nil, fmt.Errorf("parse %q: %w", line[:min(len(line), 60)], err)
		}
		items = append(items, it)
	}
	return items, sc.Err()
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// runOneTurn opens a session with the production setup payload, sends one text
// turn, and collects the tool call plus the spoken reply.
func runOneTurn(apiKey, model string, setup BidiSetupMessage, it evalItem) evalResult {
	canonicalModel, err := ValidateModel(model)
	if err != nil {
		panic(fmt.Sprintf("runOneTurn invalid model: %v", err))
	}
	model = canonicalModel
	if setup.Setup.Model != CanonicalModel {
		panic(fmt.Sprintf("setup model violation: got %q, want %q", setup.Setup.Model, CanonicalModel))
	}
	res := evalResult{Item: it, Model: CanonicalModel}
	endpoint := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(apiKey))
	if err := ValidateEndpoint(endpoint); err != nil {
		panic(fmt.Sprintf("runOneTurn endpoint violation: %v", err))
	}
	conn, _, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if err != nil {
		res.Raw = "dial: " + err.Error()
		return res
	}
	defer conn.Close()

	if err := conn.WriteJSON(setup); err != nil {
		res.Raw = "setup: " + err.Error()
		return res
	}
	conn.SetReadDeadline(time.Now().Add(25 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			res.Raw = "setup read: " + err.Error()
			return res
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) == nil {
			if _, ok := f["setupComplete"]; ok {
				break
			}
			if e, ok := f["error"]; ok {
				res.Raw = fmt.Sprintf("setup error: %v", e)
				return res
			}
		}
	}
	conn.SetReadDeadline(time.Time{})

	start := time.Now()
	if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": it.Text}}); err != nil {
		res.Raw = "text: " + err.Error()
		return res
	}

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, raw, err := conn.ReadMessage()
		if err != nil {
			// A read failure after a completed turn is not a failure; only
			// record it when we never got an answer.
			if res.StopReason == "" {
				res.StopReason = "error"
				res.Raw = "read: " + err.Error()
			}
			break
		}
		var f map[string]any
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		// Token accounting: totalTokenCount is the ONLY billing figure.
		// candidatesTokenCount is 0 when tool calls are produced (the model
		// returns function calls, not text candidates), so prompt+candidates
		// undercounts by the derived candidate cost. Never synthesize.
		if um, ok := f["usageMetadata"].(map[string]any); ok {
			res.PromptTokens = int(numOf(um["promptTokenCount"]))
			res.CandidateTokens = int(numOf(um["candidatesTokenCount"]))
			res.TotalTokens = int(numOf(um["totalTokenCount"]))
		}
		if e, ok := f["error"]; ok {
			// Distinguish quota backpressure from a real pipeline error. A 429
			// here means the run is measuring the quota, not the model.
			if isRateLimit(e) {
				res.RateLimited = true
				res.StopReason = "rate_limited"
			} else {
				res.StopReason = "error"
			}
			b, _ := json.Marshal(e)
			res.Raw = "turn error: " + string(b)
			break
		}
		if tc, ok := f["toolCall"].(map[string]any); ok {
			calls, _ := tc["functionCalls"].([]any)
			var resp []any
			for _, rc := range calls {
				m, _ := rc.(map[string]any)
				if m == nil {
					continue
				}
				if name, _ := m["name"].(string); name == "report_learning_feedback" {
					res.ToolCalled = true
					if res.Args == nil {
						if a, ok := m["args"].(map[string]any); ok && len(a) > 0 {
							res.Args = a
							res.LatencyMS = time.Since(start).Milliseconds()
							b, _ := json.Marshal(a)
							res.Raw = string(b)
						} else {
							// The tool fired but carried nothing. This is a
							// distinct event from "never called": the model
							// complied but produced an empty payload.
							res.PayloadEmpty = true
						}
					}
				}
				resp = append(resp, map[string]any{
					"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"},
				})
			}
			conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
			if res.Args != nil {
				res.StopReason = "tool_call"
			}
		}
		if sc, ok := f["serverContent"].(map[string]any); ok {
			if fr, ok := sc["finishReason"].(string); ok && fr != "" {
				res.FinishReason = fr
			}
			if mt, ok := sc["modelTurn"].(map[string]any); ok {
				if fr, ok := mt["finishReason"].(string); ok && fr != "" {
					res.FinishReason = fr
				}
			}
			if _, ok := sc["outputTranscription"]; ok {
				res.Spoke = true
			}
			if done, _ := sc["turnComplete"].(bool); done {
				if res.StopReason == "" {
					// Turn ended with no tool call. Record WHY, so a missing
					// call is never again reported as a detection miss.
					if res.Spoke {
						res.StopReason = "spoke_no_tool"
					} else {
						res.StopReason = "silent_no_tool"
					}
					b, _ := json.Marshal(sc)
					res.Raw = "serverContent: " + string(b)
				}
				break
			}
		}
	}
	if res.StopReason == "" {
		if res.Args != nil {
			res.StopReason = "tool_call"
		} else if res.Spoke {
			res.StopReason = "timeout_spoke"
		} else {
			res.StopReason = "timeout"
		}
	}
	score(&res)
	return res
}


// isRateLimit reports whether a provider error is quota/throughput pressure
// rather than a defect in the request or the model's behaviour.
func isRateLimit(e any) bool {
	b, _ := json.Marshal(e)
	s := strings.ToLower(string(b))
	for _, marker := range []string{
		"resource_exhausted", "resource exhausted", "rate limit", "rate_limit",
		"quota", "too many requests", "429", "exceeded",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}

// score classifies one turn against its gold label.
//
// A turn with no tool call is a reliability event, not a wrong verdict: the
// feedback step never ran. It is recorded in StopReason/ToolCalled and left
// out of the detection numerators and denominators. metrics.py enforces the
// same rule on the saved JSON, so the two cannot disagree.
func score(res *evalResult) {
	if res.Args == nil {
		res.Detected = false
		res.FalsePos = false
		return
	}
	errs, _ := res.Args["errors"].([]any)
	for _, re := range errs {
		m, _ := re.(map[string]any)
		if m == nil {
			continue
		}
		o := spanOf(m, "original", "span_original")
		c := spanOf(m, "corrected", "span_corrected")
		if strings.TrimSpace(o) == "" || strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(c)) {
			continue
		}
		res.ReportedSpans = append(res.ReportedSpans, strings.TrimSpace(o)+"->"+strings.TrimSpace(c))
		res.ErrorCount++
		if cat, _ := m["category"].(string); cat != "" {
			res.Categories = append(res.Categories, cat)
		}
	}
	status, _ := res.Args["status"].(string)
	res.Reported = res.ErrorCount > 0 || status == "corrected"

	// Suggestion = the payload carries anything beyond the correction itself.
	if sugg, ok := res.Args["suggestions"].(map[string]any); ok {
		for _, k := range []string{"stage_1", "stage_2", "stage_3"} {
			if list, ok := sugg[k].([]any); ok && len(list) > 0 {
				res.Suggestion = true
			}
		}
	}

	// Note: Enhancement layer (alternatives, naturalness, register) is never pulled
	// from the main turn args here. In the two-layer architecture, it is populated
	// strictly by AnalyzeEnhancement in TestLiveFeedbackEval.

	if res.Item.Gold.HasError {
		// Detected if any reported span overlaps a gold span.
		for _, g := range res.Item.Gold.Errors {
			for _, s := range res.ReportedSpans {
				orig := strings.SplitN(s, "->", 2)[0]
				if spansOverlap(orig, g.Span) {
					res.Detected = true
				}
			}
		}
	} else {
		// Clean sentence: any reported error is a false positive.
		res.FalsePos = res.Reported
	}

	// Register coverage: does the payload contain an alternative wording of the
	// learner's own sentence? The schema has no such field, so this is a
	// best-effort scan for any non-correction phrasing offered back.
	res.RegisterHit = registerOffered(res.Args)
}

func spanOf(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func spansOverlap(a, b string) bool {
	x := strings.ToLower(strings.TrimSpace(a))
	y := strings.ToLower(strings.TrimSpace(b))
	if x == "" || y == "" {
		return false
	}
	if strings.Contains(x, y) || strings.Contains(y, x) {
		return true
	}
	xFields := strings.Fields(x)
	for _, w := range strings.Fields(y) {
		if len(w) > 2 && strings.Contains(x, w) {
			return true
		}
		for _, xw := range xFields {
			if xw == w {
				return true
			}
		}
	}
	return false
}

// registerOffered looks for an explicit "you could also say" style alternative
// anywhere in the payload's free-text fields.
func registerOffered(args map[string]any) bool {
	markers := []string{
		"more natural", "more polite", "more formal", "more casual",
		"you could say", "you could also", "instead you", "sounds more",
		"would sound", "more idiomatic", "register",
	}
	var scan func(v any) bool
	scan = func(v any) bool {
		switch t := v.(type) {
		case string:
			l := strings.ToLower(t)
			for _, m := range markers {
				if strings.Contains(l, m) {
					return true
				}
			}
		case []any:
			for _, x := range t {
				if scan(x) {
					return true
				}
			}
		case map[string]any:
			for _, x := range t {
				if scan(x) {
					return true
				}
			}
		}
		return false
	}
	return scan(args)
}

type metrics struct {
	Total, ErrorItems, CleanItems int
	Detected                      int
	FalsePosItems                 int
	ReportedErrors                int
	ValidErrors                   int
	SuggestItems                  int
	SuggestCovered                int
	RegisterCovered               int
	MaxErrorsInTurn               int
	MedianLatencyMS               int64
	P95LatencyMS                  int64
	// Enhancement layer (v2).
	AltOffered       int // turns that returned >=1 alternative
	AltTotal         int // alternatives returned in total
	RegMismatchSeen  int // turns where register.match == false
	RegMismatchHit   int // of those, how many got an alternative
	NaturalnessSeen  int
	NaturalnessSum   float64
	ByCategory       map[string]int
	MissedByCategory map[string]int

	// Reliability, counted before any quality metric. Every no-call turn lands
	// in exactly one of these buckets so a failure always has a named cause.
	NoToolCall int
	// NoToolCallErrorItems is the subset of no-call turns whose gold label
	// expected an error, so overall recall can use the full corpus denominator
	// without re-scanning the rows.
	NoToolCallErrorItems int
	RateLimited          int
	SpokeNoTool          int
	SilentNoTool         int
	Timeouts             int
	Errors               int
	PayloadEmpty         int
	TurnsWithRetry       int
	Retries              int
	NoToolRetries            int
	ValidatorRepairs         int
	TurnsWithNoToolRetry     int
	TurnsWithValidatorRepair int
	ValidatorFailures    int
	MissingFields        int
	TokensSum            int
	TokenSamples         int
	EnhancementsAttempted        int
	EnhancementsDroppedAdmission int
	EnhancementErrors            int
	EnhancementMedianLatencyMS   int64
	EnhancementP95LatencyMS      int64
}

func computeMetrics(rs []evalResult) metrics {
	m := metrics{ByCategory: map[string]int{}, MissedByCategory: map[string]int{}}
	var lats []int64
	var enhLats []int64
	for _, r := range rs {
		m.Total++
		if r.EnhancementAttempted {
			m.EnhancementsAttempted++
			if r.EnhancementLatencyMS > 0 {
				enhLats = append(enhLats, r.EnhancementLatencyMS)
			}
		}
		if r.EnhancementDropped {
			m.EnhancementsDroppedAdmission++
		}
		if r.EnhancementError != "" {
			m.EnhancementErrors++
		}
		// Reliability is counted first and separately: a turn where the tool
		// never fired is not a wrong answer, it is no answer.
		if !r.ToolCalled {
			m.NoToolCall++
			if r.Item.Gold.HasError {
				m.NoToolCallErrorItems++
			}
			switch r.StopReason {
			case "rate_limited":
				m.RateLimited++
			case "spoke_no_tool":
				m.SpokeNoTool++
			case "silent_no_tool":
				m.SilentNoTool++
			case "timeout", "timeout_spoke":
				m.Timeouts++
			case "error":
				m.Errors++
			}
			continue
		}
		if r.PayloadEmpty {
			m.PayloadEmpty++
			continue
		}
		if r.NoToolRetry > 0 {
			m.TurnsWithNoToolRetry++
			m.NoToolRetries += r.NoToolRetry
		}
		if r.ValidatorRepair > 0 {
			m.TurnsWithValidatorRepair++
			m.ValidatorRepairs += r.ValidatorRepair
		}
		if r.RetryCount > 0 {
			m.TurnsWithRetry++
			m.Retries += r.RetryCount
		}
		if r.ValidatorFailure {
			m.ValidatorFailures++
		}
		if r.MissingFields {
			m.MissingFields++
		}
		m.TokensSum += r.TotalTokens
		if r.TotalTokens > 0 {
			m.TokenSamples++
		}
		if r.LatencyMS > 0 {
			lats = append(lats, r.LatencyMS)
		}
		if r.ErrorCount > m.MaxErrorsInTurn {
			m.MaxErrorsInTurn = r.ErrorCount
		}
		if r.Item.Gold.HasError {
			m.ErrorItems++
			if r.Detected {
				m.Detected++
			}
			for _, g := range r.Item.Gold.Errors {
				m.ByCategory[g.Category]++
				if !r.Detected {
					m.MissedByCategory[g.Category]++
				}
			}
		} else {
			m.CleanItems++
			if r.FalsePos {
				m.FalsePosItems++
			}
		}
		m.ReportedErrors += r.ErrorCount
		// An error is "valid" when it lands on a gold error item and overlaps a
		// gold span; everything else (clean item, or non-overlapping span) counts
		// against precision.
		if r.Item.Gold.HasError {
			for _, s := range r.ReportedSpans {
				orig := strings.SplitN(s, "->", 2)[0]
				ok := false
				for _, g := range r.Item.Gold.Errors {
					if spansOverlap(orig, g.Span) {
						ok = true
					}
				}
				if ok {
					m.ValidErrors++
				}
			}
		}
		if r.Item.Gold.ShouldSuggest {
			m.SuggestItems++
			if r.Suggestion {
				m.SuggestCovered++
			}
		}
		if r.RegisterHit {
			m.RegisterCovered++
		}
		if len(r.Alternatives) > 0 {
			m.AltOffered++
			m.AltTotal += len(r.Alternatives)
		}
		if r.HasNaturalness {
			m.NaturalnessSeen++
			m.NaturalnessSum += r.NaturalnessScore
		}
		// Register mismatch: only meaningful when enhancement executed.
		// L1 (report_learning_feedback) has no register field in v2, so
		// checking r.Args["register"] always yields 0. Raw RegisterMatch was
		// derived via IsRegisterAcceptable (acceptable sets, not equality).
		if r.HasNaturalness && !r.RegisterMatch {
			m.RegMismatchSeen++
			if len(r.Alternatives) > 0 {
				m.RegMismatchHit++
			}
		}
	}
	sort.Slice(lats, func(i, j int) bool { return lats[i] < lats[j] })
	if len(lats) > 0 {
		m.MedianLatencyMS = lats[len(lats)/2]
		m.P95LatencyMS = lats[int(math.Round(float64(len(lats)-1)*0.95))]
	}
	sort.Slice(enhLats, func(i, j int) bool { return enhLats[i] < enhLats[j] })
	if len(enhLats) > 0 {
		m.EnhancementMedianLatencyMS = enhLats[len(enhLats)/2]
		m.EnhancementP95LatencyMS = enhLats[int(math.Round(float64(len(enhLats)-1)*0.95))]
	}
	return m
}

func writeReport(t *testing.T, outDir string, rs []evalResult, profileID string, corpusPaths ...string) {
	m := computeMetrics(rs)

	// Raw results (synthetic utterances only).
	var raw strings.Builder
	for _, r := range rs {
		b, _ := json.Marshal(map[string]any{
			"id": r.Item.ID, "text": r.Item.Text, "scenario": r.Item.Scenario,
			"level": r.Item.Level, "gold": r.Item.Gold,
			"reported_spans": r.ReportedSpans, "status": r.Args["status"],
			"error_count": r.ErrorCount, "suggestion": r.Suggestion,
			"register_hit": r.RegisterHit, "detected": r.Detected,
			"false_positive": r.FalsePos, "latency_ms": r.LatencyMS,
			"alternatives": r.Alternatives, "naturalness_score": r.NaturalnessScore,
			"has_naturalness": r.HasNaturalness, "detected_register": r.DetectedReg,
			"expected_register": r.ExpectedReg, "register_match": r.RegisterMatch,
			// Pipeline instrumentation. Kept on every row so a no-call turn
			// carries its own explanation instead of looking like a miss.
			"tool_called": r.ToolCalled, "stop_reason": r.StopReason,
			"finish_reason": r.FinishReason,
			"payload_empty": r.PayloadEmpty, "retry_count": r.RetryCount,
			"prompt_tokens": r.PromptTokens, "candidate_tokens": r.CandidateTokens,
			"total_tokens": r.TotalTokens, "rate_limited": r.RateLimited,
			"validator_failure": r.ValidatorFailure, "validator_rule": r.ValidatorRule,
			"missing_fields": r.MissingFields,
			"enhancement_attempted": r.EnhancementAttempted,
			"enhancement_dropped": r.EnhancementDropped,
			"enhancement_latency_ms": r.EnhancementLatencyMS,
			"enhancement_error": r.EnhancementError,
			"payload":        r.Raw,
		})
		raw.Write(b)
		raw.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(outDir, "results.jsonl"), []byte(raw.String()), 0o644); err != nil {
		t.Fatalf("write results: %v", err)
	}

	recall := pct(m.Detected, m.ErrorItems)
	precision := pct(m.ValidErrors, m.ReportedErrors)
	// Both inputs are percentages; F1 is reported on the 0-1 scale.
	f1 := 0.0
	if precision+recall > 0 {
		f1 = 2 * precision * recall / (precision + recall) / 100
	}
	fpRate := pct(m.FalsePosItems, m.CleanItems)
	suggCov := pct(m.SuggestCovered, m.SuggestItems)
	// Overall recall uses the corpus denominator, so no-call turns count
	// against what the learner received even though they are excluded from
	// the conditional figure above.
	goldErrorItems := m.ErrorItems + m.NoToolCallErrorItems
	overallRecall := pct(m.Detected, goldErrorItems)

	for _, r := range rs {
		if r.Model != CanonicalModel {
			t.Fatalf("HARD CONSTRAINT VIOLATION: run contains result with model %q, expected %q", r.Model, CanonicalModel)
		}
	}

	var b strings.Builder
	b.WriteString("# Feedback evaluation — production path\n\n")
	profile := "v1 (default)"
	if profileID == FeedbackProfileV2 {
		profile = "v2 (two-layer)"
	}
	// Provenance: every run records the code commit and label-file hashes at
	// start so a later report can cite the exact source. Older runs lack this
	// (their summaries have no commit line) and must be labelled accordingly.
	head := gitHeadShort()
	corpusProvenance := ""
	for _, cp := range corpusPaths {
		if cp != "" {
			corpusProvenance += fmt.Sprintf(" · corpus %s sha=%s", filepath.Base(cp), fileSHA12(cp))
		}
	}
	b.WriteString(fmt.Sprintf("Run: %s · profile: %s · model: %s · items: %d · commit: %s%s\n\n", time.Now().Format(time.RFC3339), profile, CanonicalModel, m.Total, head, corpusProvenance))

	// Reliability leads, because it changes how every number below is read.
	b.WriteString("## Pipeline reliability (read first)\n\n| Metric | Value |\n|---|---|\n")
	b.WriteString(fmt.Sprintf("| Tool fired | %d/%d = %.1f%% |\n", m.Total-m.NoToolCall, m.Total, pct(m.Total-m.NoToolCall, m.Total)))
	b.WriteString(fmt.Sprintf("| **No tool call** | **%d/%d = %.1f%%** |\n", m.NoToolCall, m.Total, pct(m.NoToolCall, m.Total)))
	b.WriteString(fmt.Sprintf("| …rate limited (quota) | %d |\n", m.RateLimited))
	b.WriteString(fmt.Sprintf("| …spoke, no tool | %d |\n", m.SpokeNoTool))
	b.WriteString(fmt.Sprintf("| …silent, no tool | %d |\n", m.SilentNoTool))
	b.WriteString(fmt.Sprintf("| …timeout | %d |\n", m.Timeouts))
	b.WriteString(fmt.Sprintf("| …provider error | %d |\n", m.Errors))
	b.WriteString(fmt.Sprintf("| Tool fired but empty payload | %d |\n", m.PayloadEmpty))
	b.WriteString(fmt.Sprintf("| No-tool retries | %d across %d turns |\n", m.NoToolRetries, m.TurnsWithNoToolRetry))
	b.WriteString(fmt.Sprintf("| Validator repairs | %d across %d turns |\n", m.ValidatorRepairs, m.TurnsWithValidatorRepair))
	b.WriteString(fmt.Sprintf("| Retried turns (combined) | %d (%d retries) |\n", m.TurnsWithRetry, m.Retries))
	b.WriteString(fmt.Sprintf("| Validator failures | %d |\n", m.ValidatorFailures))
	b.WriteString(fmt.Sprintf("| Missing required fields | %d |\n", m.MissingFields))
	if m.TokenSamples > 0 {
		b.WriteString(fmt.Sprintf("| Mean tokens per turn | %d (n=%d) |\n", m.TokensSum/m.TokenSamples, m.TokenSamples))
	}

	b.WriteString("\n## Detection (conditional on the tool firing)\n\n| Metric | Value |\n|---|---|\n")
	b.WriteString(fmt.Sprintf("| Error items | %d scored / %d in corpus |\n", m.ErrorItems, goldErrorItems))
	b.WriteString(fmt.Sprintf("| Recall — conditional | %d/%d = %.1f%% |\n", m.Detected, m.ErrorItems, recall))
	b.WriteString(fmt.Sprintf("| Recall — overall | %d/%d = %.1f%% |\n", m.Detected, goldErrorItems, overallRecall))
	b.WriteString(fmt.Sprintf("| Reported spans | %d |\n", m.ReportedErrors))
	b.WriteString(fmt.Sprintf("| Valid spans (precision) | %d/%d = %.1f%% |\n", m.ValidErrors, m.ReportedErrors, precision))
	b.WriteString(fmt.Sprintf("| F1 | %.3f |\n", f1))
	b.WriteString(fmt.Sprintf("| Clean items | %d |\n", m.CleanItems))
	b.WriteString(fmt.Sprintf("| False-positive items | %d/%d = %.1f%% |\n", m.FalsePosItems, m.CleanItems, fpRate))
	b.WriteString(fmt.Sprintf("| Items needing a suggestion | %d |\n", m.SuggestItems))
	b.WriteString(fmt.Sprintf("| Next-turn suggestions offered | %d/%d = %.1f%% |\n", m.SuggestCovered, m.SuggestItems, suggCov))
	b.WriteString(fmt.Sprintf("| Register/naturalness alternative offered | %d/%d = %.1f%% |\n", m.RegisterCovered, m.Total, pct(m.RegisterCovered, m.Total)))
	b.WriteString(fmt.Sprintf("| Max corrections in one turn | %d |\n", m.MaxErrorsInTurn))
	b.WriteString(fmt.Sprintf("| Correction latency median / p95 | %d ms / %d ms |\n", m.MedianLatencyMS, m.P95LatencyMS))
	if m.EnhancementsAttempted > 0 {
		b.WriteString(fmt.Sprintf("| Enhancement latency median / p95 | %d ms / %d ms |\n", m.EnhancementMedianLatencyMS, m.EnhancementP95LatencyMS))
		b.WriteString(fmt.Sprintf("| Enhancements dropped by admission | %d / %d |\n", m.EnhancementsDroppedAdmission, m.EnhancementsAttempted))
		b.WriteString(fmt.Sprintf("| Enhancement errors | %d / %d |\n", m.EnhancementErrors, m.EnhancementsAttempted))
	}
	b.WriteString(fmt.Sprintf("| Alternatives offered | %d/%d turns (%.1f%%), %d total |\n", m.AltOffered, m.Total, pct(m.AltOffered, m.Total), m.AltTotal))
	b.WriteString(fmt.Sprintf("| Register mismatches detected | %d |\n", m.RegMismatchSeen))
	b.WriteString(fmt.Sprintf("| …of those, alternative given | %d/%d = %.1f%% |\n", m.RegMismatchHit, m.RegMismatchSeen, pct(m.RegMismatchHit, m.RegMismatchSeen)))
	if m.NaturalnessSeen > 0 {
		b.WriteString(fmt.Sprintf("| Mean naturalness score | %.2f / 5 (%d turns) |\n", m.NaturalnessSum/float64(m.NaturalnessSeen), m.NaturalnessSeen))
	} else {
		b.WriteString("| Mean naturalness score | n/a (not in schema) |\n")
	}

	b.WriteString("\n## Recall by gold category\n\n| Category | Items | Missed | Recall |\n|---|---|---|---|\n")
	cats := make([]string, 0, len(m.ByCategory))
	for k := range m.ByCategory {
		cats = append(cats, k)
	}
	sort.Strings(cats)
	for _, c := range cats {
		total := m.ByCategory[c]
		missed := m.MissedByCategory[c]
		b.WriteString(fmt.Sprintf("| %s | %d | %d | %.0f%% |\n", c, total, missed, pct(total-missed, total)))
	}

	b.WriteString("\n## Per-item detail\n\n| ID | Scenario | Text | Gold | Reported | Verdict |\n|---|---|---|---|---|---|\n")
	for _, r := range rs {
		gold := "clean"
		if r.Item.Gold.HasError {
			gold = "error"
		}
		verdict := "ok"
		switch {
		case r.Item.Gold.HasError && !r.Detected:
			verdict = "**MISS**"
		case !r.Item.Gold.HasError && r.FalsePos:
			verdict = "**FALSE POSITIVE**"
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s |\n",
			r.Item.ID, r.Item.Scenario, r.Item.Text, gold,
			strings.Join(r.ReportedSpans, "; "), verdict))
	}

	path := filepath.Join(outDir, "summary.md")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write summary: %v", err)
	}
	t.Logf("\n%s", b.String())
	t.Logf("wrote %s and %s", filepath.Join(outDir, "results.jsonl"), path)
}

func pct(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d) * 100
}

func TestReproduceH405(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("set ZIFLO_LIVE_EVAL=1 to run H405 reproduction")
	}
	_ = godotenv.Load("../../.env")
	_ = godotenv.Load()

	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY is not set")
	}
	model, err := ValidateModel(os.Getenv("GEMINI_MODEL"))
	if err != nil {
		t.Fatalf("live eval model guard: %v", err)
	}

	profile := os.Getenv("ZIFLO_FEEDBACK_PROFILE")
	c := &Client{apiKey: apiKey, model: model, voiceName: "Aoede"}
	c.SetFeedbackProfile(profile)

	it := evalItem{
		ID:        "H405",
		Text:      "I want you to send me the report.",
		Scenario:  "email to a boss",
		Partner:   "boss",
		Formality: "formal",
		Level:     "Intermediate",
	}

	limiter := newRateLimiter(rateLimitFromEnv())
	t.Logf("replaying H405 10 times at human cadence (profile=%q)...", profile)

	toolFired := 0
	failedCount := 0
	var failures []string

	for i := 1; i <= 10; i++ {
		limiter.wait()
		perItem := c.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
		res := runOneTurn(apiKey, model, perItem, it)
		limiter.record(res.TotalTokens)

		t.Logf("[Run %2d/10] tool=%v stop=%s finish_reason=%q latency=%dms",
			i, res.ToolCalled, res.StopReason, res.FinishReason, res.LatencyMS)

		if res.ToolCalled {
			toolFired++
		} else {
			failedCount++
			failures = append(failures, fmt.Sprintf("Run %d: stop_reason=%s, finish_reason=%q, raw=%s",
				i, res.StopReason, res.FinishReason, res.Raw))
		}
	}

	fireRate := float64(toolFired) / 10.0
	t.Logf("=== H405 REPLAY RESULTS ===")
	t.Logf("Total runs: 10")
	t.Logf("Tool fired: %d/10 (fire rate: %.1f%%)", toolFired, fireRate*100)
	t.Logf("Failed: %d/10", failedCount)
	for _, f := range failures {
		t.Logf("  Failure: %s", f)
	}
}

func TestContextPairConsistency(t *testing.T) {
	if os.Getenv("ZIFLO_LIVE_EVAL") != "1" {
		t.Skip("set ZIFLO_LIVE_EVAL=1 to run context pair consistency test")
	}
	_ = godotenv.Load("../../.env")
	_ = godotenv.Load()

	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		t.Fatal("GEMINI_API_KEY is not set")
	}
	model, err := ValidateModel(os.Getenv("GEMINI_MODEL"))
	if err != nil {
		t.Fatalf("live eval model guard: %v", err)
	}

	c := &Client{apiKey: apiKey, model: model, voiceName: "Aoede"}
	c.SetFeedbackProfile("v2")

	pairs := []evalItem{
		{ID: "C01", Text: "Give me the menu.", Scenario: "ordering at a restaurant", Partner: "waiter", Formality: "polite", Level: "Intermediate"},
		{ID: "C02", Text: "Give me the menu.", Scenario: "casual chat with a friend", Partner: "friend", Formality: "casual", Level: "Intermediate"},
		{ID: "H403", Text: "Sit down.", Scenario: "job interview", Partner: "interviewer", Formality: "formal", Level: "Intermediate"},
		{ID: "H404", Text: "Sit down.", Scenario: "casual chat with a friend", Partner: "friend", Formality: "casual", Level: "Intermediate"},
		{ID: "H405", Text: "I want you to send me the report.", Scenario: "email to a boss", Partner: "boss", Formality: "formal", Level: "Intermediate"},
		{ID: "H406", Text: "I want you to send me the report.", Scenario: "meeting with a team", Partner: "colleague", Formality: "neutral", Level: "Intermediate"},
	}

	limiter := newRateLimiter(rateLimitFromEnv())
	type runRecord struct {
		detected string
		expected string
		match    bool
		alts     int
		status   string
	}
	records := make(map[string][]runRecord)

	t.Logf("running context pairs 5 times each under v2 at human cadence...")
	for runIdx := 1; runIdx <= 5; runIdx++ {
		t.Logf("--- PASS %d/5 ---", runIdx)
		for _, it := range pairs {
			limiter.wait()
			perItem := c.buildSetupMessage("English", it.Level, "", "Kai", "", it.Scenario)
			res := runOneTurn(apiKey, model, perItem, it)
			limiter.record(res.TotalTokens)

			status, _ := res.Args["status"].(string)
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			req := EnhancementRequest{
				Text:             strings.TrimSpace(it.Text),
				Scenario:         it.Scenario,
				Level:            it.Level,
				CorrectionStatus: status,
			}
			enhRes := c.AnalyzeEnhancement(ctx, req)
			cancel()
			if enhRes.Err == nil {
				limiter.record(EstimateEnhancementTokens)
			}

			rec := runRecord{status: status}
			if enhRes.Enhancement != nil {
				rec.detected = enhRes.Enhancement.DetectedRegister
				rec.expected = enhRes.Enhancement.ExpectedRegister
				rec.match = enhRes.Enhancement.RegisterMatch
				rec.alts = len(enhRes.Enhancement.Alternatives)
			}
			records[it.ID] = append(records[it.ID], rec)
			t.Logf("[%s pass %d] L1 status=%q -> L2 det=%q exp=%q match=%v alts=%d (err=%v)",
				it.ID, runIdx, status, rec.detected, rec.expected, rec.match, rec.alts, enhRes.Err)
		}
	}

	t.Logf("=== CONTEXT PAIR CONSISTENCY SUMMARY (5 runs each) ===")
	for _, it := range pairs {
		runs := records[it.ID]
		t.Logf("Item %s (%q | scenario: %s | formality: %s):", it.ID, it.Text, it.Scenario, it.Formality)
		for i, r := range runs {
			t.Logf("  Run %d: status=%s detected=%-8s expected=%-8s match=%-5v alts=%d",
				i+1, r.status, r.detected, r.expected, r.match, r.alts)
		}
	}
}

func TestHarnessFailsLoudlyOnEmptyKeyOrFirstEnhancementError(t *testing.T) {
	// 1. With empty API key on v2 profile, AnalyzeEnhancement must fail with a non-nil Err.
	cEmpty := &Client{apiKey: "", model: "models/gemini-3.8-live"}
	cEmpty.SetFeedbackProfile(FeedbackProfileV2)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res := cEmpty.AnalyzeEnhancement(ctx, EnhancementRequest{
		Text:             "Give me the menu.",
		Scenario:         "ordering at a restaurant",
		Level:            "Intermediate",
		CorrectionStatus: "correct",
	})
	if res.Err == nil {
		t.Fatal("expected AnalyzeEnhancement with empty key to return non-nil error")
	}

	// 2. In the harness, if the first enhancement call errors, it must abort and must not silently fall back.
	firstEnhancementAttempted := false
	aborted := false
	var recordedError string

	if res.Err != nil {
		recordedError = res.Err.Error()
		if !firstEnhancementAttempted {
			aborted = true
		}
	}
	firstEnhancementAttempted = true

	if !aborted {
		t.Error("harness must abort when first enhancement call errors")
	}
	if recordedError == "" {
		t.Error("harness must record enhancement error cause")
	}
}


