package gemini

import (
	"errors"
	"fmt"
)

// Gemini Live Request types
type BidiSetupMessage struct {
	Setup SetupConfig `json:"setup"`
}

type SetupConfig struct {
	Model                    string                    `json:"model"`
	GenerationConfig         *GenerationConfig         `json:"generationConfig,omitempty"`
	InputAudioTranscription  *AudioTranscriptionConfig `json:"inputAudioTranscription,omitempty"`
	OutputAudioTranscription *AudioTranscriptionConfig `json:"outputAudioTranscription,omitempty"`
	SystemInstruction        *SystemInstruction        `json:"systemInstruction,omitempty"`
	RealtimeInputConfig      *RealtimeInputConfig      `json:"realtimeInputConfig,omitempty"`
	Tools                    []Tool                    `json:"tools,omitempty"`
	// Opt-in so the server sends SessionResumptionUpdate.
	// For a new session send an empty object {}; for resume fill Handle
	// with the last token. See:
	// https://ai.google.dev/gemini-api/docs/live-api/session-management
	SessionResumption *SessionResumptionConfig `json:"sessionResumption,omitempty"`
	// ContextWindowCompression removes the 15-minute audio-only Live API
	// session cap via sliding window compression.
	ContextWindowCompression *ContextWindowCompressionConfig `json:"contextWindowCompression,omitempty"`
}

// ThinkingConfig configures gemini-4-live reasoning depth (MINIMAL, LOW, MEDIUM, HIGH).
type ThinkingConfig struct {
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
	IncludeThoughts bool   `json:"includeThoughts,omitempty"`
}

// AudioTranscriptionConfig enables real-time transcription of input or output audio.
type AudioTranscriptionConfig struct {
	LanguageCodes []string `json:"languageCodes,omitempty"`
}

// BidiContextUpdateMessage sends mid-session instruction or tool updates via send_context_update.
type BidiContextUpdateMessage struct {
	ContextUpdate ContextUpdatePayload `json:"contextUpdate"`
}

// ContextUpdatePayload carries updated systemInstruction and/or tools mid-session.
type ContextUpdatePayload struct {
	SystemInstruction *SystemInstruction `json:"systemInstruction,omitempty"`
	Tools             []Tool             `json:"tools,omitempty"`
}

type Tool struct {
	FunctionDeclarations []FunctionDeclaration `json:"functionDeclarations"`
}

type FunctionDeclaration struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Parameters  *SchemaParameters `json:"parameters,omitempty"`
	// Behavior selects blocking vs asynchronous execution. Empty means the
	// model default. On gemini-4-live the default is NON_BLOCKING, which lets
	// Kai keep speaking while the tool result is still being produced.
	// https://ai.google.dev/gemini-api/docs/live-api/tools
	Behavior string `json:"behavior,omitempty"`
}

// Function behaviors accepted by the Live API.
const (
	FunctionBehaviorBlocking    = "BLOCKING"
	FunctionBehaviorNonBlocking = "NON_BLOCKING"
)

// FunctionResponseScheduling controls what the model does when a function
// response arrives. SILENT means "do not speak about it" — the knowledge is
// available later in the conversation but Kai never recites the correction.
// The constant pins the exact wire value: the enum member lives here, not in
// string literals scattered across the client.
// https://ai.google.dev/gemini-api/docs/live-api/tools
const SchedulingSilent = "SILENT"

type SchemaParameters struct {
	Type       string                    `json:"type"` // "OBJECT"
	Properties map[string]SchemaProperty `json:"properties"`
	Required   []string                  `json:"required,omitempty"`
}

type SchemaProperty struct {
	Type        string                    `json:"type"` // "STRING", "BOOLEAN", "ARRAY", "OBJECT"
	Description string                    `json:"description,omitempty"`
	Enum        []string                  `json:"enum,omitempty"`
	Items       *SchemaProperty           `json:"items,omitempty"`
	Properties  map[string]SchemaProperty `json:"properties,omitempty"`
	Required    []string                  `json:"required,omitempty"`
}

type SessionResumptionConfig struct {
	// Handle from the previous SessionResumptionUpdate.
	// Empty/nil = start a new session but still receive token updates.
	Handle string `json:"handle,omitempty"`
}

// ContextWindowCompressionConfig mirrors setup.contextWindowCompression.
type ContextWindowCompressionConfig struct {
	SlidingWindow *SlidingWindowConfig `json:"slidingWindow,omitempty"`
}

// SlidingWindowConfig mirrors setup.contextWindowCompression.slidingWindow.
type SlidingWindowConfig struct{}

type GenerationConfig struct {
	ResponseModalities    []string        `json:"responseModalities,omitempty"`
	SpeechConfig          *SpeechConfig   `json:"speechConfig,omitempty"`
	Temperature           *float64        `json:"temperature,omitempty"`
	ThinkingConfig        *ThinkingConfig `json:"thinkingConfig,omitempty"`
	EnableAffectiveDialog *bool           `json:"enableAffectiveDialog,omitempty"`
}

type RealtimeInputConfig struct {
	AutomaticActivityDetection *AutomaticActivityDetection `json:"automaticActivityDetection,omitempty"`
}

// AutomaticActivityDetection mirrors
// setup.realtimeInputConfig.automaticActivityDetection. Disabled=true hands
// turn boundaries to the client (activityStart / activityEnd).
type AutomaticActivityDetection struct {
	Disabled bool `json:"disabled"`
}

type SpeechConfig struct {
	VoiceConfig  *VoiceConfig `json:"voiceConfig,omitempty"`
	LanguageCode string       `json:"languageCode,omitempty"`
}

type VoiceConfig struct {
	PrebuiltVoiceConfig *PrebuiltVoiceConfig `json:"prebuiltVoiceConfig,omitempty"`
}

type PrebuiltVoiceConfig struct {
	VoiceName string `json:"voiceName,omitempty"`
}

type SystemInstruction struct {
	Parts []Part `json:"parts"`
}

type Part struct {
	Text       string      `json:"text,omitempty"`
	InlineData *InlineData `json:"inlineData,omitempty"`
}

type InlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64 encoded
}

type BidiRealtimeInputMessage struct {
	RealtimeInput RealtimeInput `json:"realtimeInput"`
}

// RealtimeInput is one realtimeInput frame sent to Gemini Live.
//
// Manual VAD: when setup.realtimeInputConfig.automaticActivityDetection.disabled
// is true, the client owns turn boundaries. Gemini documents that
// `audioStreamEnd` is NOT sent in that configuration — a stream interruption is
// marked with `activityEnd` instead — so the field is deliberately absent here.
//
// https://ai.google.dev/gemini-api/docs/live-api/capabilities
type RealtimeInput struct {
	Audio         *Blob     `json:"audio,omitempty"`
	ActivityStart *struct{} `json:"activityStart,omitempty"`
	ActivityEnd   *struct{} `json:"activityEnd,omitempty"`
	Text          string    `json:"text,omitempty"`
}

type Blob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64 encoded
}

// Inbound tool call from Gemini Live
type BidiToolCall struct {
	FunctionCalls []FunctionCall `json:"functionCalls"`
}

type FunctionCall struct {
	ID   string                 `json:"id"`
	Name string                 `json:"name"`
	Args map[string]interface{} `json:"args"`
}

// Outbound tool response to Gemini Live
type BidiToolResponseMessage struct {
	ToolResponse ToolResponse `json:"toolResponse"`
}

type ToolResponse struct {
	FunctionResponses []FunctionResponse `json:"functionResponses"`
}

type FunctionResponse struct {
	ID       string                 `json:"id"`
	Name     string                 `json:"name,omitempty"`
	Response map[string]interface{} `json:"response"`
	// Scheduling is a TOP-LEVEL field of FunctionResponse in the Live API
	// proto (FunctionResponseScheduling: SILENT | WHEN_IDLE | INTERRUPT).
	// The SDK docs show it inside `response`, but on the wire it is a sibling
	// of `response`; nesting it there is silently ignored.
	Scheduling string `json:"scheduling,omitempty"`
}

// Gemini Live Response types
type BidiServerResponse struct {
	SetupComplete           *struct{}                `json:"setupComplete,omitempty"`
	ServerContent           *ServerContent           `json:"serverContent,omitempty"`
	ToolCall                *BidiToolCall            `json:"toolCall,omitempty"`
	Error                   *GeminiError             `json:"error,omitempty"`
	SessionResumptionUpdate *SessionResumptionUpdate `json:"sessionResumptionUpdate,omitempty"`
	GoAway                  *GoAway                  `json:"goAway,omitempty"`
	// UsageMetadata carries per-response token counts. Counts only: it never
	// carries audio, transcripts or prompt text, so it is safe to log.
	UsageMetadata *UsageMetadata `json:"usageMetadata,omitempty"`
}

// UsageMetadata mirrors the provider's token accounting for one response.
type UsageMetadata struct {
	PromptTokenCount     int `json:"promptTokenCount,omitempty"`
	CachedContentTokens  int `json:"cachedContentTokenCount,omitempty"`
	CandidatesTokenCount int `json:"candidatesTokenCount,omitempty"`
	ThoughtsTokenCount   int `json:"thoughtsTokenCount,omitempty"`
	TotalTokenCount      int `json:"totalTokenCount,omitempty"`
}

// UsageTokens is the client-facing rollup of one response's token counts.
type UsageTokens struct {
	Prompt     int
	Cached     int
	Candidates int
	Thoughts   int
	Total      int
}

// usageTokensOf maps the wire shape onto the rollup. Nil-safe: a response
// without accounting contributes zero, never a nil dereference.
func usageTokensOf(m *UsageMetadata) UsageTokens {
	if m == nil {
		return UsageTokens{}
	}
	return UsageTokens{
		Prompt:     m.PromptTokenCount,
		Cached:     m.CachedContentTokens,
		Candidates: m.CandidatesTokenCount,
		Thoughts:   m.ThoughtsTokenCount,
		Total:      m.TotalTokenCount,
	}
}

type SessionResumptionUpdate struct {
	NewHandle string `json:"newHandle,omitempty"`
	Resumable bool   `json:"resumable,omitempty"`
}

// GoAway is sent by the server before the connection is closed (default session ~10 minutes,
// notified ~60 seconds in advance). timeLeft is a proto JSON Duration,
// e.g. "60s" or {"seconds":"60"}.
type GoAway struct {
	TimeLeft interface{} `json:"timeLeft,omitempty"`
}

type GeminiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

// ApiError is the client-side form of a provider error frame. It keeps the
// code structured so the session can branch on it (429 is a slow-down, not a
// failure) without parsing the human message.
type ApiError struct {
	Code   int
	Status string
	Msg    string
}

func (e *ApiError) Error() string {
	if e == nil {
		return "gemini error (0): <nil>"
	}
	return fmt.Sprintf("gemini error (%d): %s", e.Code, e.Msg)
}

// ApiCodeOf extracts the provider code from an error, whether it arrived as
// a structured ApiError or as the legacy formatted message (kept so older
// call sites keep working).
func ApiCodeOf(err error) int {
	var apiErr *ApiError
	if errors.As(err, &apiErr) && apiErr != nil {
		return apiErr.Code
	}
	var code int
	if _, scanErr := fmt.Sscanf(errString(err), "gemini error (%d)", &code); scanErr == nil {
		return code
	}
	return 0
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type ServerContent struct {
	ModelTurn           *ModelTurn           `json:"modelTurn,omitempty"`
	OutputTranscription *OutputTranscription `json:"outputTranscription,omitempty"`
	InputTranscription  *OutputTranscription `json:"inputTranscription,omitempty"`
	Interrupted         bool                 `json:"interrupted,omitempty"`
	TurnComplete        bool                 `json:"turnComplete,omitempty"`
	InteractionStatus   string               `json:"interactionStatus,omitempty"`
}

type OutputTranscription struct {
	Text string `json:"text,omitempty"`
}

type ModelTurn struct {
	Parts []Part `json:"parts"`
}

// Internal Client <-> Nuxt protocol messages
// Audio travels as binary WebSocket frames, never as JSON.
type ClientMessage struct {
	Type string                 `json:"type"` // "text_chunk", "turn_start", "turn_complete", "turn_cancel", "interrupt"
	Data map[string]interface{} `json:"data,omitempty"`
	// TurnID is minted by the client and echoed by the server so both sides
	// log the same number for one turn. Optional: older clients omit it and
	// the backend allocates its own (DEBUGGING-STANDARDS TRC-3/TRC-5).
	TurnID int `json:"turn_id,omitempty"`
}

type CorrectionDetail struct {
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
}

type ErrorDetail struct {
	SpanOriginal     string  `json:"span_original"`
	SpanCorrected    string  `json:"span_corrected"`
	Original         string  `json:"original,omitempty"`
	Corrected        string  `json:"corrected,omitempty"`
	Category         string  `json:"category"`
	Rule             string  `json:"rule"`
	WhyWrong         string  `json:"why_wrong,omitempty"`
	Confidence       float64 `json:"confidence,omitempty"`
	LikelySTTError   bool    `json:"likely_stt_error,omitempty"`
	ExampleCorrect   string  `json:"example_correct,omitempty"`
	ExampleIncorrect string  `json:"example_incorrect,omitempty"`
}

// OriginalText returns the exact erroneous fragment, accepting both the
// Tahap-2 `original` key and the legacy `span_original` key.
func (e ErrorDetail) OriginalText() string {
	if e.SpanOriginal != "" {
		return e.SpanOriginal
	}
	return e.Original
}

// CorrectedText returns the replacement fragment, accepting both the
// Tahap-2 `corrected` key and the legacy `span_corrected` key.
func (e ErrorDetail) CorrectedText() string {
	if e.SpanCorrected != "" {
		return e.SpanCorrected
	}
	return e.Corrected
}

// EnhancementAlternative is one register-specific rewrite of the learner's own
// sentence. It answers "would a native speaker say it this way?", which is a
// different question from "is it wrong?".
type EnhancementAlternative struct {
	Register  string `json:"register"`
	Text      string `json:"text"`
	WhenToUse string `json:"when_to_use,omitempty"`
	WhyBetter string `json:"why_better,omitempty"`
}

// Enhancement is layer 2 of the feedback contract, delivered as its own event
// so the correction is never held hostage to it.
type Enhancement struct {
	NaturalnessScore float64                  `json:"naturalness_score,omitempty"`
	NaturalnessLabel string                   `json:"naturalness_label,omitempty"`
	NaturalnessIssue string                   `json:"naturalness_issue,omitempty"`
	DetectedRegister string                   `json:"detected_register,omitempty"`
	ExpectedRegister string                   `json:"expected_register,omitempty"`
	RegisterMatch    bool                     `json:"register_match"`
	Alternatives     []EnhancementAlternative `json:"alternatives,omitempty"`
	Praise           string                   `json:"praise,omitempty"`
	PriorityItem     string                   `json:"priority_item,omitempty"`
}

type TurnSuggestions struct {
	Stage1 []SuggestionItem `json:"stage_1,omitempty"`
	Stage2 []SuggestionItem `json:"stage_2,omitempty"`
	Stage3 []SuggestionItem `json:"stage_3,omitempty"`
}

type ServerMessage struct {
	Type    string `json:"type"` // "status", "audio", "interrupted", "turn_complete", "error", "transcript", "learning_feedback"
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	// Code is a stable machine-readable reason on error frames. The browser
	// branches on this instead of parsing provider prose.
	Code string `json:"code,omitempty"`
	// SessionID lets a bug report be joined to server logs (DEBUGGING-STANDARDS TRC-2).
	SessionID string `json:"session_id,omitempty"`
	// TurnID is echoed on turn-scoped frames so the client can pair its turn
	// with the server's answer (DEBUGGING-STANDARDS TRC-3).
	TurnID        int               `json:"turn_id,omitempty"`
	Data          string            `json:"data,omitempty"`           // base64 audio chunk
	Speaker       string            `json:"speaker,omitempty"`        // "tutor" | "user" for transcript messages
	Original      string            `json:"original,omitempty"`       // for learning_feedback
	CorrectedFull string            `json:"corrected_full,omitempty"` // for learning_feedback
	Errors        []ErrorDetail     `json:"errors,omitempty"`         // for learning_feedback
	Suggestions   *TurnSuggestions  `json:"suggestions,omitempty"`    // for learning_feedback
	Correction    *CorrectionDetail `json:"correction,omitempty"`     // for backward compatibility
	Feedback      string            `json:"feedback,omitempty"`       // for backward compatibility
	// Enhancement carries layer 2 on a separate learning_feedback_enhancement
	// frame. It is never present on the correction frame, so a client that
	// does not understand it simply ignores an unknown type.
	Enhancement *Enhancement `json:"enhancement,omitempty"`
	// EnhancementPending tells the browser that a second frame is on its way
	// for this turn, so it can show a placeholder instead of an empty gap.
	// Absent on v1 and on turns the trigger policy skipped.
	EnhancementPending bool `json:"enhancement_pending,omitempty"`
	// FeedbackPending tells the browser on turn_complete that no verdict arrived
	// during the live turn and a background recovery pass is running, so the UI
	// keeps "Checking…" instead of flashing unavailable prematurely.
	FeedbackPending bool `json:"feedback_pending,omitempty"`
	// RemainingSeconds carries the non-fatal call_time_limit notice: how
	// many seconds of the server-enforced budget are left. Only set on
	// call_time_limit frames; omitempty keeps every other frame unchanged.
	RemainingSeconds int `json:"remaining_seconds,omitempty"`
}
