package gemini

// TurnResult captures the outcome of a single live turn for evaluation and retry policies.
type TurnResult struct {
	ToolCalled bool
	StopReason string // "tool_call", "spoke_no_tool", "silent_no_tool", "timeout", "rate_limited", "error"
	// FirstStopReason is set only when a retry happened: it is the class of
	// the first attempt, so recovery can be measured per failure class.
	FirstStopReason string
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

// ExecuteTurnWithV2Retry executes a turn runner, applying a single retry ONLY
// when profile == FeedbackProfileV2 and the first attempt produced no verdict:
// spoke_no_tool, silent_no_tool (G11 class), or a provider error (H304 class).
//
// It never retries on rate_limited (429) or timeout: a 429 means the budget is
// already exhausted and a timeout is slow, so a second attempt makes both worse.
// Every executed turn (including retries) records its tokens into onRecord.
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
	if !RetryableStopReason(res.StopReason) {
		return res
	}
	// Perform single retry.
	retryRes := runner()
	if onRecord != nil {
		onRecord(retryRes.TotalTokens)
	}
	retryRes.RetryCount = 1
	retryRes.FirstStopReason = res.StopReason
	return retryRes
}

// RetryableStopReason is the closed set of first-attempt classes worth one
// retry. 429 and timeout are deliberately absent.
func RetryableStopReason(reason string) bool {
	switch reason {
	case "spoke_no_tool", "silent_no_tool", "error":
		return true
	default:
		return false
	}
}
