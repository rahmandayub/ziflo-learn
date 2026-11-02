// backend/internal/gemini/types_test.go
package gemini

import (
	"encoding/json"
	"testing"
)

func TestBidiToolCallUnmarshal(t *testing.T) {
	raw := `{
		"toolCall": {
			"functionCalls": [{
				"id": "call-123",
				"name": "report_learning_feedback",
				"args": {
					"original": "go",
					"replacement": "went",
					"feedback": "Try 'went' for past actions",
					"category": "tense"
				}
			}]
		}
	}`

	var resp BidiServerResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("Failed to unmarshal BidiServerResponse: %v", err)
	}

	if resp.ToolCall == nil {
		t.Fatal("Expected ToolCall to be non-nil")
	}
	if len(resp.ToolCall.FunctionCalls) != 1 {
		t.Fatalf("Expected 1 function call, got %d", len(resp.ToolCall.FunctionCalls))
	}
	fc := resp.ToolCall.FunctionCalls[0]
	if fc.ID != "call-123" || fc.Name != "report_learning_feedback" {
		t.Errorf("Unexpected function call: %+v", fc)
	}
	if fc.Args["original"] != "go" || fc.Args["replacement"] != "went" {
		t.Errorf("Unexpected args: %+v", fc.Args)
	}
}

func TestBidiToolResponseMarshal(t *testing.T) {
	msg := BidiToolResponseMessage{
		ToolResponse: ToolResponse{
			FunctionResponses: []FunctionResponse{
				{
					ID:       "call-123",
					Name:     "report_learning_feedback",
					Response: map[string]interface{}{"status": "ok"},
				},
			},
		},
	}

	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Failed to marshal BidiToolResponseMessage: %v", err)
	}
	expected := `{"toolResponse":{"functionResponses":[{"id":"call-123","name":"report_learning_feedback","response":{"status":"ok"}}]}}`
	if string(b) != expected {
		t.Errorf("Expected %s, got %s", expected, string(b))
	}
}

func TestServerMessageWithCorrection(t *testing.T) {
	msg := ServerMessage{
		Type: "learning_feedback",
		Correction: &CorrectionDetail{
			Original:    "go",
			Replacement: "went",
		},
		Feedback: "Try 'went' for past actions",
	}

	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Failed to marshal ServerMessage: %v", err)
	}

	var parsed ServerMessage
	if err := json.Unmarshal(b, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal ServerMessage: %v", err)
	}
	if parsed.Type != "learning_feedback" || parsed.Correction.Original != "go" {
		t.Errorf("Unexpected unmarshaled server message: %+v", parsed)
	}
}

func TestServerMessageWithSuggestions(t *testing.T) {
	msg := ServerMessage{
		Type:   "learning_feedback",
		Status: "correct",
		Suggestions: &TurnSuggestions{
			Stage1: []SuggestionItem{
				{Text: "Think about pets you like.", TranslationID: "Pikirkan tentang hewan peliharaan yang kamu suka."},
			},
			Stage2: []SuggestionItem{
				{Text: "I usually prefer...", TranslationID: "Saya biasanya lebih suka..."},
			},
			Stage3: []SuggestionItem{
				{Text: "I think cats are easier.", TranslationID: "Menurut saya kucing lebih mudah."},
			},
		},
	}

	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Failed to marshal ServerMessage with suggestions: %v", err)
	}

	var parsed ServerMessage
	if err := json.Unmarshal(b, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal ServerMessage: %v", err)
	}
	if parsed.Suggestions == nil {
		t.Fatal("Expected Suggestions to be non-nil")
	}
	if len(parsed.Suggestions.Stage3) != 1 || parsed.Suggestions.Stage3[0].TranslationID != "Menurut saya kucing lebih mudah." {
		t.Errorf("Unexpected suggestions payload: %+v", parsed.Suggestions)
	}
}

// Usage mapping carries counts only, and tolerates absent or partial shapes:
// accounting must never break the read loop.
func TestUsageTokensOfMapsCounts(t *testing.T) {
	got := usageTokensOf(&UsageMetadata{
		PromptTokenCount: 1200, CachedContentTokens: 300,
		CandidatesTokenCount: 150, ThoughtsTokenCount: 400, TotalTokenCount: 2050,
	})
	if got != (UsageTokens{Prompt: 1200, Cached: 300, Candidates: 150, Thoughts: 400, Total: 2050}) {
		t.Errorf("counts must map one-to-one, got %+v", got)
	}
	if got := usageTokensOf(nil); got != (UsageTokens{}) {
		t.Errorf("nil metadata must map to zero, got %+v", got)
	}
	got = usageTokensOf(&UsageMetadata{TotalTokenCount: 7})
	if got.Total != 7 || got.Prompt != 0 {
		t.Errorf("partial metadata must map present counts, got %+v", got)
	}
}

// ApiCodeOf reads the structured code, falls back to the legacy formatted
// message, and reports 0 when there is no code at all.
func TestApiCodeOfReadsBothShapes(t *testing.T) {
	if got := ApiCodeOf(&ApiError{Code: 429, Msg: "quota"}); got != 429 {
		t.Errorf("structured code must win, got %d", got)
	}
	if got := ApiCodeOf(codeErr("gemini error (500): boom")); got != 500 {
		t.Errorf("legacy message code must parse, got %d", got)
	}
	if got := ApiCodeOf(codeErr("dial failed")); got != 0 {
		t.Errorf("codeless errors must report 0, got %d", got)
	}
	if got := ApiCodeOf(nil); got != 0 {
		t.Errorf("nil must report 0, got %d", got)
	}
	if new(ApiError).Error() == "" {
		t.Error("nil-receiver Error must still render")
	}
}

type codeStringError string

func (e codeStringError) Error() string { return string(e) }

func codeErr(s string) error { return codeStringError(s) }
