package gemini

import (
	"testing"
)

func TestExecuteTurnWithV2Retry(t *testing.T) {
	t.Run("RetriesOnSpokeNoToolUnderV2", func(t *testing.T) {
		calls := 0
		var recordedTokens []int
		runner := func() TurnResult {
			calls++
			if calls == 1 {
				return TurnResult{ToolCalled: false, StopReason: "spoke_no_tool", TotalTokens: 2500}
			}
			return TurnResult{ToolCalled: true, StopReason: "tool_call", TotalTokens: 2800}
		}

		res := ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, func(tok int) {
			recordedTokens = append(recordedTokens, tok)
		})

		if calls != 2 {
			t.Fatalf("expected 2 calls, got %d", calls)
		}
		if !res.ToolCalled {
			t.Errorf("expected ToolCalled=true after retry")
		}
		if res.StopReason != "tool_call" {
			t.Errorf("expected StopReason=tool_call, got %s", res.StopReason)
		}
		if res.RetryCount != 1 {
			t.Errorf("expected RetryCount=1, got %d", res.RetryCount)
		}
		if len(recordedTokens) != 2 || recordedTokens[0] != 2500 || recordedTokens[1] != 2800 {
			t.Errorf("expected recorded tokens [2500, 2800], got %v", recordedTokens)
		}
	})

	t.Run("NoRetryUnderV1", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			return TurnResult{ToolCalled: false, StopReason: "spoke_no_tool", TotalTokens: 2500}
		}

		res := ExecuteTurnWithV2Retry("", runner, nil)
		if calls != 1 {
			t.Fatalf("expected 1 call under v1, got %d", calls)
		}
		if res.RetryCount != 0 {
			t.Errorf("expected RetryCount=0, got %d", res.RetryCount)
		}
	})

	t.Run("NoRetryOnRateLimited429", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			return TurnResult{ToolCalled: false, StopReason: "rate_limited", TotalTokens: 0}
		}

		res := ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, nil)
		if calls != 1 {
			t.Fatalf("expected 1 call on rate limit, got %d", calls)
		}
		if res.StopReason != "rate_limited" {
			t.Errorf("expected StopReason=rate_limited, got %s", res.StopReason)
		}
	})

	t.Run("NoRetryOnTimeout", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			return TurnResult{ToolCalled: false, StopReason: "timeout", TotalTokens: 0}
		}

		_ = ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, nil)
		if calls != 1 {
			t.Fatalf("expected 1 call on timeout, got %d", calls)
		}
	})

	t.Run("RetriesOnProviderError", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			if calls == 1 {
				return TurnResult{ToolCalled: false, StopReason: "error", TotalTokens: 0}
			}
			return TurnResult{ToolCalled: true, StopReason: "tool_call", TotalTokens: 900}
		}

		res := ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, nil)
		if calls != 2 {
			t.Fatalf("expected 2 calls on provider error, got %d", calls)
		}
		if res.FirstStopReason != "error" {
			t.Errorf("FirstStopReason = %q, want error", res.FirstStopReason)
		}
		if !res.ToolCalled {
			t.Error("recovered attempt must report ToolCalled")
		}
	})

	t.Run("RetriesOnSilentNoTool", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			if calls == 1 {
				return TurnResult{ToolCalled: false, StopReason: "silent_no_tool", TotalTokens: 100}
			}
			return TurnResult{ToolCalled: true, StopReason: "tool_call", TotalTokens: 800}
		}

		res := ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, nil)
		if calls != 2 {
			t.Fatalf("expected 2 calls on silent_no_tool, got %d", calls)
		}
		if res.FirstStopReason != "silent_no_tool" {
			t.Errorf("FirstStopReason = %q, want silent_no_tool", res.FirstStopReason)
		}
	})

	t.Run("NoRetryOnSuccessfulRetryableClassAfterV1", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			return TurnResult{ToolCalled: false, StopReason: "silent_no_tool"}
		}
		if res := ExecuteTurnWithV2Retry("", runner, nil); res.RetryCount != 0 || calls != 1 {
			t.Fatalf("v1 must not retry: calls=%d retry=%d", calls, res.RetryCount)
		}
	})

	t.Run("NoRetryOnSuccessfulToolCall", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			return TurnResult{ToolCalled: true, StopReason: "tool_call", TotalTokens: 2500}
		}

		res := ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, nil)
		if calls != 1 {
			t.Fatalf("expected 1 call on tool_call, got %d", calls)
		}
		if res.RetryCount != 0 {
			t.Errorf("expected RetryCount=0, got %d", res.RetryCount)
		}
	})

	t.Run("RetryFailsCleanlyPreservingRetryCount", func(t *testing.T) {
		calls := 0
		runner := func() TurnResult {
			calls++
			return TurnResult{ToolCalled: false, StopReason: "spoke_no_tool", TotalTokens: 2000}
		}

		res := ExecuteTurnWithV2Retry(FeedbackProfileV2, runner, nil)
		if calls != 2 {
			t.Fatalf("expected 2 calls, got %d", calls)
		}
		if res.RetryCount != 1 {
			t.Errorf("expected RetryCount=1, got %d", res.RetryCount)
		}
		if res.ToolCalled {
			t.Errorf("expected ToolCalled=false")
		}
	})
}
