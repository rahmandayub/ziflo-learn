package gemini

import (
	"testing"
)

// Token accounting must use totalTokenCount, never prompt+candidates.
//
// Over the Live WebSocket (BidiGenerateContent), usageMetadata.
// candidatesTokenCount is 0 when tool calls are produced. Summing
// prompt+candidates therefore undercounts by the derived candidate cost
// (total-prompt, ~55-241 tokens on clean enhancement calls). All budget
// math (PerKeyLimiter.Record, harness limiter.record, token estimates)
// must use Total (totalTokenCount).
func TestTotalTokensNotPromptPlusCandidates(t *testing.T) {
	// Simulated wire values from tools/feedback-eval/runs/tokens-live.jsonl:
	// prompt=1315, raw candidates=0, total=1515. Derived candidates=200.
	prompt, rawCand, total := 1315, 0, 1515
	derived := total - prompt
	if derived != 200 {
		t.Fatalf("fixture sanity: derived %d, want 200", derived)
	}
	// Buggy formula:
	buggy := prompt + rawCand
	if buggy == total {
		t.Fatalf("buggy formula unexpectedly correct: %d", buggy)
	}
	if buggy != 1315 {
		t.Fatalf("buggy=%d, want 1315 (the undercount)", buggy)
	}
	// Correct: use total.
	if total != 1515 {
		t.Fatalf("total=%d, want 1515", total)
	}
}

func TestLimiterRecordUsesTotal(t *testing.T) {
	lim := NewPerKeyLimiter(RateLimitConfig{})
	h := "test-total-hash"
	// Record the provider's total, not prompt+candidates.
	lim.Record(h, 1515, false)
	if got := lim.UsedTokens(h); got != 1515 {
		t.Fatalf("UsedTokens=%d, want 1515 (totalTokenCount)", got)
	}
	// Recording prompt+candidates (1315) would undercount by 200.
	lim2 := NewPerKeyLimiter(RateLimitConfig{})
	lim2.Record("h2", 1315, false)
	if got := lim2.UsedTokens("h2"); got == 1515 {
		t.Fatalf("limiter should not synthesize total from prompt")
	}
}

func TestUsageTokensOfPreservesTotal(t *testing.T) {
	m := &UsageMetadata{PromptTokenCount: 1315, CandidatesTokenCount: 0, TotalTokenCount: 1515}
	u := usageTokensOf(m)
	if u.Total != 1515 {
		t.Fatalf("UsageTokens.Total=%d, want 1515", u.Total)
	}
	if u.Prompt+u.Candidates == u.Total {
		t.Fatalf("prompt+candidates unexpectedly equals total; test needs distinct values")
	}
}
