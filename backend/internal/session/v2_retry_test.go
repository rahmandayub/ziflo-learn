package session

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

// (a) a turn where the model spoke but omitted the tool call triggers a single retry under v2
func TestV2SpokeNoToolTriggersSingleRetry(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile: gemini.FeedbackProfileV2,
	}
	sess, received := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)

	sess.beginTurnTimeline(1)
	sess.handleTranscription("user", "I want to ordering coffee.")

	// Mark model spoke audio without tool call
	sess.tlMu.Lock()
	sess.timeline.hadAudio = true
	sess.timeline.hadToolCall = false
	sess.tlMu.Unlock()

	var retryCalls atomic.Int32
	sess.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		retryCalls.Add(1)
		if text != "I want to ordering coffee." {
			t.Errorf("expected text %q, got %q", "I want to ordering coffee.", text)
		}
		return gemini.TurnResult{
			ToolCalled:  true,
			StopReason:  "tool_call",
			TotalTokens: 1400,
			Args: map[string]any{
				"status":         "corrected",
				"original":       text,
				"corrected_full": "I want to order coffee.",
				"errors": []any{
					map[string]any{
						"original":  "ordering",
						"corrected": "order",
						"category":  "grammar",
						"rule":      "Use base verb after want to",
					},
				},
			},
		}
	}

	// The retry runs off the provider read loop, so completion is observed
	// through its delivered frame rather than through a synchronous call.
	sess.handleTurnComplete()

	// Verify learning_feedback was delivered to the client
	msg := waitFrame(t, received, "learning_feedback")
	if got := retryCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 retry call under v2 spoke_no_tool, got %d", got)
	}
	if msg.Status != "corrected" {
		t.Errorf("expected delivered status 'corrected', got %q", msg.Status)
	}
	if msg.CorrectedFull != "I want to order coffee." {
		t.Errorf("expected CorrectedFull 'I want to order coffee.', got %q", msg.CorrectedFull)
	}

	// Verify a second handleTurnComplete does not retry again (single retry only)
	sess.handleTurnComplete()
	if got := retryCalls.Load(); got != 1 {
		t.Errorf("expected retryCalls to remain 1 on subsequent turnComplete, got %d", got)
	}
}

// (b) that retry is counted in the per-key bucket
func TestV2RetryCountsTokensInPerKeyBucket(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile: gemini.FeedbackProfileV2,
	}
	sess, _ := newCaptureSession(t, cfg)

	lim := gemini.NewPerKeyLimiter(gemini.RateLimitConfig{
		TPMCeiling:       4500,
		SafetyPct:        10,
		V2BudgetPct:      50,
		MinTurnSpacingMs: 0,
	})
	sess.SetLimiter(lim)
	sess.keyHash = "test-key-hash"

	sess.beginTurnTimeline(2)
	sess.handleTranscription("user", "She go to school yesterday.")

	sess.tlMu.Lock()
	sess.timeline.hadAudio = true
	sess.timeline.hadToolCall = false
	sess.tlMu.Unlock()

	sess.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		return gemini.TurnResult{
			ToolCalled:  true,
			StopReason:  "tool_call",
			TotalTokens: 1750,
			Args: map[string]any{
				"status":         "corrected",
				"original":       text,
				"corrected_full": "She went to school yesterday.",
			},
		}
	}

	sess.handleTurnComplete()

	// Wait for the async retry's accounting to settle.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && lim.UsedTokens("test-key-hash") != 1750 {
		time.Sleep(2 * time.Millisecond)
	}

	// Verify that the retry recorded exactly 1750 tokens in the per-key bucket
	if got := lim.UsedTokens("test-key-hash"); got != 1750 {
		t.Fatalf("expected 1750 tokens recorded in per-key bucket, got %d", got)
	}

	// In a 5000 TPM bucket (4500 effective), 1750 used + 1500 estV2 + 1925 estMain = 5175 > 4500,
	// so AdmitEnhancement must be denied.
	admitted := lim.AdmitEnhancement("test-key-hash")
	if admitted {
		t.Errorf("expected 1750 retry tokens to push bucket over limit and deny admission, but was admitted")
	}
}

// (c) a 429 on retry is not retried again
func TestV2RetryRateLimited429NotRetriedAgain(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile: gemini.FeedbackProfileV2,
	}
	sess, _ := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)

	sess.beginTurnTimeline(3)
	sess.handleTranscription("user", "Hello there.")

	sess.tlMu.Lock()
	sess.timeline.hadAudio = true
	sess.timeline.hadToolCall = false
	sess.tlMu.Unlock()

	var retryCalls atomic.Int32
	sess.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		retryCalls.Add(1)
		return gemini.TurnResult{
			ToolCalled:  false,
			StopReason:  "rate_limited",
			TotalTokens: 0,
		}
	}

	sess.handleTurnComplete()

	deadline := time.Now().Add(2 * time.Second)
	for retryCalls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if got := retryCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 retry attempt on 429 rate limit, got %d", got)
	}

	// Another call to handleTurnComplete must still not re-trigger
	sess.handleTurnComplete()
	if got := retryCalls.Load(); got != 1 {
		t.Errorf("expected retryCalls to remain 1, got %d", got)
	}
}

// (d) the retry does not trigger under v1
func TestV1DoesNotTriggerRetryOnSpokeNoTool(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile: "", // v1 default
	}
	sess, _ := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)

	sess.beginTurnTimeline(4)
	sess.handleTranscription("user", "I want to ordering coffee.")

	sess.tlMu.Lock()
	sess.timeline.hadAudio = true
	sess.timeline.hadToolCall = false
	sess.tlMu.Unlock()

	retryCalls := 0
	sess.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		retryCalls++
		return gemini.TurnResult{ToolCalled: true, StopReason: "tool_call"}
	}

	sess.handleTurnComplete()

	if retryCalls != 0 {
		t.Fatalf("retry must NEVER trigger under v1 profile, got %d calls", retryCalls)
	}
}

// (e) a silent turn with a user transcript (G11 class) also gets one retry under v2.
func TestV2SilentNoToolTriggersSingleRetry(t *testing.T) {
	cfg := &config.Config{FeedbackProfile: gemini.FeedbackProfileV2}
	sess, received := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)

	sess.beginTurnTimeline(5)
	sess.handleTranscription("user", "I am very tired so I go to sleep now.")

	sess.tlMu.Lock()
	sess.timeline.hadAudio = false
	sess.timeline.hadToolCall = false
	sess.tlMu.Unlock()

	var retryCalls atomic.Int32
	sess.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		retryCalls.Add(1)
		return gemini.TurnResult{
			ToolCalled:  true,
			StopReason:  "tool_call",
			TotalTokens: 900,
			Args: map[string]any{
				"status":         "corrected",
				"original":       text,
				"corrected_full": "I am very tired so I am going to sleep now.",
			},
		}
	}

	sess.handleTurnComplete()
	msg := waitFrame(t, received, "learning_feedback")
	if got := retryCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 retry for a silent turn, got %d", got)
	}
	if msg.Status != "corrected" {
		t.Errorf("expected delivered status corrected, got %q", msg.Status)
	}
}

// (f) a retry must not fire for a turn with no user transcript (mute input).
func TestV2MuteTurnDoesNotRetry(t *testing.T) {
	cfg := &config.Config{FeedbackProfile: gemini.FeedbackProfileV2}
	sess, _ := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)

	sess.beginTurnTimeline(6)
	sess.tlMu.Lock()
	sess.timeline.hadAudio = false
	sess.tlMu.Unlock()

	var retryCalls atomic.Int32
	sess.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		retryCalls.Add(1)
		return gemini.TurnResult{ToolCalled: true, StopReason: "tool_call"}
	}

	sess.handleTurnComplete()
	time.Sleep(20 * time.Millisecond)
	if got := retryCalls.Load(); got != 0 {
		t.Fatalf("mute turn must not retry, got %d calls", got)
	}
}
