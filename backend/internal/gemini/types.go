package gemini

// Gemini Live Request types
type BidiSetupMessage struct {
	Setup SetupConfig `json:"setup"`
}

type SetupConfig struct {
	Model               string               `json:"model"`
	GenerationConfig    *GenerationConfig    `json:"generationConfig,omitempty"`
	SystemInstruction   *SystemInstruction   `json:"systemInstruction,omitempty"`
	RealtimeInputConfig *RealtimeInputConfig `json:"realtimeInputConfig,omitempty"`
	// Opt-in so the server sends SessionResumptionUpdate.
	// For a new session send an empty object {}; for resume fill Handle
	// with the last token. See:
	// https://ai.google.dev/gemini-api/docs/live-api/session-management
	SessionResumption *SessionResumptionConfig `json:"sessionResumption,omitempty"`
}

type SessionResumptionConfig struct {
	// Handle from the previous SessionResumptionUpdate.
	// Empty/nil = start a new session but still receive token updates.
	Handle string `json:"handle,omitempty"`
}

type GenerationConfig struct {
	ResponseModalities []string      `json:"responseModalities,omitempty"`
	SpeechConfig       *SpeechConfig `json:"speechConfig,omitempty"`
}

type RealtimeInputConfig struct {
	AutomaticActivityDetection *AutomaticActivityDetection `json:"automaticActivityDetection,omitempty"`
}

type AutomaticActivityDetection struct {
	Disabled bool `json:"disabled,omitempty"`
}

type SpeechConfig struct {
	VoiceConfig *VoiceConfig `json:"voiceConfig,omitempty"`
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

type RealtimeInput struct {
	Audio          *Blob     `json:"audio,omitempty"`
	AudioStreamEnd bool      `json:"audioStreamEnd,omitempty"`
	ActivityStart  *struct{} `json:"activityStart,omitempty"`
	ActivityEnd    *struct{} `json:"activityEnd,omitempty"`
	Text           string    `json:"text,omitempty"`
}

type Blob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64 encoded
}

// Gemini Live Response types
type BidiServerResponse struct {
	SetupComplete           *struct{}                `json:"setupComplete,omitempty"`
	ServerContent           *ServerContent           `json:"serverContent,omitempty"`
	Error                   *GeminiError             `json:"error,omitempty"`
	SessionResumptionUpdate *SessionResumptionUpdate `json:"sessionResumptionUpdate,omitempty"`
	GoAway                  *GoAway                  `json:"goAway,omitempty"`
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

type ServerContent struct {
	ModelTurn           *ModelTurn           `json:"modelTurn,omitempty"`
	OutputTranscription *OutputTranscription `json:"outputTranscription,omitempty"`
	InputTranscription  *OutputTranscription `json:"inputTranscription,omitempty"`
	Interrupted         bool                 `json:"interrupted,omitempty"`
	TurnComplete        bool                 `json:"turnComplete,omitempty"`
}

type OutputTranscription struct {
	Text string `json:"text,omitempty"`
}

type ModelTurn struct {
	Parts []Part `json:"parts"`
}

// Internal Client <-> Nuxt protocol messages
type ClientMessage struct {
	Type string                 `json:"type"` // "setup", "audio_chunk", "ping"
	Data map[string]interface{} `json:"data,omitempty"`
}

type ServerMessage struct {
	Type    string `json:"type"` // "status", "audio", "interrupted", "turn_complete", "error", "transcript", "pong"
	Status  string `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	Data    string `json:"data,omitempty"`    // base64 audio chunk
	Speaker string `json:"speaker,omitempty"` // "kai" | "user" for transcript messages
}
