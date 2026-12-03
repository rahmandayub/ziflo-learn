package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// AnalyzeCorrection executes a standalone Layer 1 correction call over the Live WebSocket.
// It is used for production recovery when a live voice/text turn completed without
// report_learning_feedback.
//
// Dial-retry (never for 429): a single retry on dial failure BEFORE any audio is
// safe (no user-visible duplication). 429s are never retried.
func (c *Client) AnalyzeCorrection(ctx context.Context, text, targetLang, userLevel, scenario, persona string) TurnResult {
	start := time.Now()
	dialRetried := false
	conn, err := c.dialLive(ctx)
	if err != nil {
		if IsRateLimitError(err) {
			return TurnResult{StopReason: "rate_limited", LatencyMS: time.Since(start).Milliseconds()}
		}
		// Single dial retry before any audio on transient failure (never for 429).
		dialRetried = true
		if conn2, err2 := c.dialLive(ctx); err2 == nil {
			conn = conn2
		} else {
			if IsRateLimitError(err2) {
				return TurnResult{StopReason: "rate_limited", LatencyMS: time.Since(start).Milliseconds(), RetryCount: 1}
			}
			return TurnResult{StopReason: "error", LatencyMS: time.Since(start).Milliseconds(), RetryCount: 1}
		}
	}
	defer conn.Close()

	// Build focused correction-only prompt matching the active session profile.
	// Remove opening-greeting / topic-kickoff chatter so the standalone session
	// evaluates the learner's utterance directly and invokes the tool.
	sysPrompt := BuildSystemPrompt(targetLang, userLevel, "", persona, scenario)
	if c.profileFor() == FeedbackProfileV2 {
		if i := strings.Index(sysPrompt, "\nPedagogical Tool Rules (English Learning MVP):"); i >= 0 {
			sysPrompt = sysPrompt[:i]
		}
		sysPrompt += BuildFeedbackRulesV2()
	}
	sysPrompt += "\nRecovery Task: You are analyzing ONE isolated learner utterance from an ongoing practice call. Do NOT greet the learner, ask to pick a topic, or skip the tool. Immediately call `report_learning_feedback` once for the utterance."

	// Clone tool declarations with blocking behavior ("") so the standalone
	// recovery call emits the tool call deterministically instead of speaking first
	// and omitting the tool.
	rawTools := c.buildToolsForProfile()
	tools := make([]Tool, len(rawTools))
	for i, tool := range rawTools {
		decls := make([]FunctionDeclaration, len(tool.FunctionDeclarations))
		copy(decls, tool.FunctionDeclarations)
		for j := range decls {
			decls[j].Behavior = ""
		}
		tools[i] = Tool{FunctionDeclarations: decls}
	}

	var thinkingCfg *ThinkingConfig
	if c.thinkingLevel != "" {
		thinkingCfg = &ThinkingConfig{ThinkingLevel: c.thinkingLevel}
	}

	setup := BidiSetupMessage{Setup: SetupConfig{
		Model:             c.model,
		Tools:             tools,
		SystemInstruction: &SystemInstruction{Parts: []Part{{Text: sysPrompt}}},
		GenerationConfig: &GenerationConfig{
			ResponseModalities: []string{"AUDIO"},
			ThinkingConfig:     thinkingCfg,
		},
	}}
	if err := conn.WriteJSON(setup); err != nil {
		return TurnResult{StopReason: "error", LatencyMS: time.Since(start).Milliseconds()}
	}
	if err := awaitSetup(ctx, conn); err != nil {
		if IsRateLimitError(err) {
			return TurnResult{StopReason: "rate_limited", LatencyMS: time.Since(start).Milliseconds()}
		}
		return TurnResult{StopReason: "error", LatencyMS: time.Since(start).Milliseconds()}
	}
	promptInput := "Analyze this learner utterance and invoke report_learning_feedback once:\n" + text
	if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": promptInput}}); err != nil {
		return TurnResult{StopReason: "error", LatencyMS: time.Since(start).Milliseconds()}
	}

	var (
		args        map[string]any
		toolCalled  bool
		totalTokens int
		stopReason  = "spoke_no_tool"
	)

	for {
		if err := ctx.Err(); err != nil {
			return TurnResult{StopReason: "timeout", TotalTokens: totalTokens, LatencyMS: time.Since(start).Milliseconds()}
		}
		_, raw, err := conn.ReadMessage()
		if err != nil {
			if IsRateLimitError(err) {
				return TurnResult{StopReason: "rate_limited", TotalTokens: totalTokens, LatencyMS: time.Since(start).Milliseconds()}
			}
			break
		}
		var f map[string]any
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		if e, ok := f["error"]; ok {
			b, _ := json.Marshal(e)
			err := errors.New(string(b))
			if IsRateLimitError(err) {
				return TurnResult{StopReason: "rate_limited", TotalTokens: totalTokens, LatencyMS: time.Since(start).Milliseconds()}
			}
			return TurnResult{StopReason: "error", TotalTokens: totalTokens, LatencyMS: time.Since(start).Milliseconds()}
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
				if name, _ := m["name"].(string); name == "report_learning_feedback" && !toolCalled {
					if a, ok := m["args"].(map[string]any); ok {
						args = a
						toolCalled = true
						stopReason = "tool_call"
					}
				}
				resp = append(resp, map[string]any{
					"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"},
				})
			}
			_ = conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
			if toolCalled {
				break
			}
		}
		if sc, ok := f["serverContent"].(map[string]any); ok && sc["turnComplete"] == true {
			break
		}
	}

	lat := time.Since(start).Milliseconds()
	retry := 0
	if dialRetried {
		retry = 1
	}
	return TurnResult{
		ToolCalled:  toolCalled,
		StopReason:  stopReason,
		Args:        args,
		TotalTokens: totalTokens,
		LatencyMS:   lat,
		RetryCount:  retry,
	}
}
