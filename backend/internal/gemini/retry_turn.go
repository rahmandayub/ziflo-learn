package gemini

// TurnResult captures the outcome of a single live turn for evaluation and retry policies.
type TurnResult struct {
	ToolCalled      bool
	StopReason      string // "tool_call", "spoke_no_tool", "silent_no_tool", "timeout", "rate_limited", "error"
	RetryCount      int
	TotalTokens     int
	PromptTokens    int
	CandidateTokens int
	LatencyMS       int64
	Args            map[string]any
	Raw             string
}

// TurnRunner executes one live turn and returns its TurnResult.
type TurnRunner func() TurnResult

// ExecuteTurnWithV2Retry executes a turn runner, applying a single retry ONLY when
// profile == FeedbackProfileV2 and stop_reason == "spoke_no_tool".
// It never retries on rate_limited (429), timeout, errors, or silent_no_tool.
// Every executed turn (including retries) records its tokens into onRecord (e.g. rate limiter).
func ExecuteTurnWithV2Retry(
	profile string,
	runner TurnRunner,
	onRecord func(tokens int),
) TurnResult {
	res := runner()
	if onRecord != nil {
		onRecord(res.TotalTokens)
	}
	if profile != FeedbackProfileV2 {
		return res
	}
	// Only spoke_no_tool triggers retry.
	if res.StopReason != "spoke_no_tool" {
		return res
	}
	// Perform single retry
	retryRes := runner()
	if onRecord != nil {
		onRecord(retryRes.TotalTokens)
	}
	retryRes.RetryCount = 1
	if retryRes.ToolCalled {
		return retryRes
	}
	return retryRes
}
