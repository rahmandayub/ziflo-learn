package gemini

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"runtime/debug"
	"ziflo/backend/internal/obs"
)

type LearningFeedbackData struct {
	Status            string
	Original          string
	CorrectedFull     string
	Errors            []ErrorDetail
	Suggestions       *TurnSuggestions
	LegacyOriginal    string
	LegacyReplacement string
	LegacyFeedback    string
	LegacyCategory    string
}

type ClientCallbacks struct {
	OnSetupComplete    func()
	OnAudioChunk       func(data string)
	OnTranscription    func(speaker, text string)
	OnInterrupted      func()
	OnTurnComplete     func()
	OnError            func(err error)
	OnApiError         func(err error)
	OnClose            func()
	OnResumptionUpdate func(newHandle string)
	OnGoAway           func(timeLeft string)
	OnLearningFeedback func(data LearningFeedbackData)
	// OnUsage fires for every response carrying usageMetadata, with that
	// response's token counts. The session accumulates them into the open
	// turn's timeline so each turn reports what it cost — counts only, never
	// content.
	OnUsage func(UsageTokens)
	// OnToolCallReceived fires when a report_learning_feedback call arrives,
	// before the FunctionResponse is sent. The session uses it to stamp the
	// per-turn event timeline (Task 1).
	OnToolCallReceived func()
	// OnToolResponseSent fires after the FunctionResponse is sent, carrying
	// the scheduling value that was put on the wire. In the delayed
	// (benchmark) path it fires after the delay, so the timeline measures
	// the real round-trip.
	OnToolResponseSent func(scheduling string)
}

type Client struct {
	apiKey    string
	model     string
	voiceName string
	conn      *websocket.Conn
	writeMu   sync.Mutex
	callbacks ClientCallbacks
	isClosed  bool
	closeMu   sync.Mutex

	suppressOnClose atomic.Bool

	// log is the injected sink. Nil-safe helpers below fall back to the stdlib
	// logger, so tests and embedders can construct a Client without one
	// (LOG-17, DEC-4).
	log *obs.Logger

	// toolResponseDelay simulates a slow tool round-trip for the latency
	// benchmark (cmd/latencybench). Zero in production, where the response is
	// acknowledged immediately to keep audio flowing.
	toolResponseDelay time.Duration

	// correctionMode selects the tool-call contract:	//   "nonblocking" -> the measured cell-C contract: the declaration
	//                    carries behavior NON_BLOCKING, the response is
	//                    scheduled SILENT, and the system instruction orders
	//                    speech before the tool call, so Kai speaks first
	//                    while the correction is produced. The failed WHEN_IDLE
	//                    and instruction-less variants were removed; there is
	//                    no scheduling knob because nothing else measured safe.
	//   anything else -> the original blocking contract.
	correctionMode string

	// feedbackProfile selects the feedback contract: "" (v1, default) or "v2".
	// Set once from config; the gemini package never reads the environment.
	feedbackProfile string

	// Dedup for Kai transcripts: gemini-3.8-live emits the same sentence
	// via both modelTurn.parts[].text and outputTranscription.text. The
	// read loop runs on one goroutine, but guard with a mutex so tests
	// driving callbacks concurrently stay safe.
	kaiMu       sync.Mutex
	lastKaiText string
	lastKaiAt   time.Time
}

func NewClient(apiKey, model, voiceName string, callbacks ClientCallbacks) *Client {
	canonicalModel, err := ValidateModel(model)
	if err != nil {
		log.Fatalf("gemini client initialization: %v", err)
	}
	if voiceName == "" {
		voiceName = "Aoede"
	}
	return &Client{
		apiKey:    apiKey,
		model:     canonicalModel,
		voiceName: voiceName,
		callbacks: callbacks,
	}
}

// SetLogger injects the sink. Callers set it once after construction.
func (c *Client) SetLogger(l *obs.Logger) { c.log = l }

// SetCorrectionMode selects the tool-call contract (see Client.correctionMode).
func (c *Client) SetCorrectionMode(mode string) { c.correctionMode = mode }

// SetFeedbackProfile selects the feedback contract ("" = v1, "v2" = two-layer).
// Matching is trimmed and case-insensitive so a stray space in .env cannot
// silently leave the product on v1.
func (c *Client) SetFeedbackProfile(p string) {
	if strings.ToLower(strings.TrimSpace(p)) == FeedbackProfileV2 {
		c.feedbackProfile = FeedbackProfileV2
		return
	}
	c.feedbackProfile = ""
}

// ResolvedScheduling reports the scheduling value that will be put on the
// wire for the current contract: SILENT for nonblocking, empty for blocking
// (no scheduling field). There is exactly one nonblocking contract because
// WHEN_IDLE wedged the session in measurement and SILENT-without-speech-first
// muted every turn; see the correction-path spec.
func (c *Client) ResolvedScheduling() string {
	if !c.nonBlockingCorrections() {
		return ""
	}
	return SchedulingSilent
}

// nonBlockingCorrections reports whether the asynchronous contract is active.
func (c *Client) nonBlockingCorrections() bool {
	return c.correctionMode == "nonblocking"
}

// shouldForwardKaiText drops exact-duplicate Kai transcripts arriving from
// the two parallel channels (modelTurn.parts[].text + outputTranscription).
// Incremental streaming sends distinct prefixes, so only an identical repeat
// within a short window is suppressed. Counts only, never text.
func (c *Client) shouldForwardKaiText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	c.kaiMu.Lock()
	defer c.kaiMu.Unlock()
	now := time.Now()
	if trimmed == c.lastKaiText && now.Sub(c.lastKaiAt) < 10*time.Second {
		return false
	}
	c.lastKaiText = trimmed
	c.lastKaiAt = now
	return true
}

// SetToolResponseDelay makes the tool acknowledgement wait before it is sent,
// so the latency benchmark can measure a slow tool round-trip. Never used in
// production: zero means "acknowledge immediately".
func (c *Client) SetToolResponseDelay(d time.Duration) { c.toolResponseDelay = d }

// scrubStrings redacts embedded credentials from free-form string arguments.
// The obs sink scrubs values on its own path, but the stdlib fallback below
// has no sink: without this, a transport error echoing the request URL would
// print the API key to stdout.
func scrubStrings(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if s, ok := a.(string); ok {
			out[i] = obs.RedactSecrets(s)
			continue
		}
		out[i] = a
	}
	return out
}

// logDebug emits per-frame detail; dropped unless the sink enables debug.
func (c *Client) logDebug(event string, args ...any) {
	if c.log != nil {
		c.log.Debug(event, scrubStrings(args)...)
	}
}

// logInfo emits a lifecycle transition.
func (c *Client) logInfo(event string, args ...any) {
	args = scrubStrings(args)
	if c.log != nil {
		c.log.Info(event, args...)
		return
	}
	log.Printf("[GEMINI] %s", event)
}

// logWarn emits a self-corrected or degraded condition.
func (c *Client) logWarn(event string, args ...any) {
	args = scrubStrings(args)
	if c.log != nil {
		c.log.Warn(event, args...)
		return
	}
	log.Printf("[GEMINI] %s", event)
}

// logError emits a failed outcome or violated invariant.
func (c *Client) logError(event string, args ...any) {
	args = scrubStrings(args)
	if c.log != nil {
		c.log.Error(event, args...)
		return
	}
	log.Printf("[GEMINI] %s", event)
}

func (c *Client) Connect() error {
	endpoint := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(c.apiKey))
	if err := ValidateEndpoint(endpoint); err != nil {
		return fmt.Errorf("gemini connect: %w", err)
	}
	canonicalModel, err := ValidateModel(c.model)
	if err != nil {
		return fmt.Errorf("gemini connect: %w", err)
	}
	c.model = canonicalModel

	conn, _, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if err != nil {
		return fmt.Errorf("failed to dial Gemini Live API: %w", err)
	}
	c.conn = conn

	// Start reading loop
	go c.readLoop()

	return nil
}

func (c *Client) SendSetup(targetLanguage, userLevel, customPrompt string) error {
	return c.SendSetupWithResume(targetLanguage, userLevel, customPrompt, "", "", "")
}

func BuildSystemPrompt(targetLanguage, userLevel, customPrompt, personaName, topic string) string {
	tutorName := personaName
	if tutorName == "" {
		tutorName = "Kai"
	}
	systemPrompt := "You are " + tutorName + ", a warm, patient, and encouraging native language tutor. " +
		"Your primary goal is to help the user practice speaking through natural conversation.\n" +
		"Rules:\n" +
		"1. Speak naturally with clear pronunciation and realistic conversational pacing.\n" +
		"2. Keep spoken responses concise (1 to 2 sentences) to encourage the user to speak more.\n" +
		"3. If the user makes a mistake, gently acknowledge the intended thought without presupposing facts they did not clearly state. If the utterance was ambiguous, briefly confirm ('So you're usually a night owl but trying mornings, right?') before continuing.\n" +
		"4. When the learner says they are stuck, hesitant, or asks for help ('I'm stuck', 'I don't know'), provide concrete scaffolding: a simpler restatement of the question plus a sentence starter (e.g. \"You can say: 'I usually...'\") rather than only comforting phrases.\n" +
		"5. Code-switching: When the learner speaks or types non-English words (such as Indonesian 'Iya, sama'), warmly acknowledge it and immediately offer the English equivalent in a supportive style (e.g., \"Nice! In English you could say: 'Me too.' Try saying it!\") and keep the conversation going smoothly."

	if targetLanguage != "" {
		systemPrompt = fmt.Sprintf("%s\nTarget Language: %s.", systemPrompt, targetLanguage)
	}
	if userLevel != "" {
		systemPrompt = fmt.Sprintf("%s\nUser Level: %s.", systemPrompt, userLevel)
	}
	// Dynamic conversation topic from the welcome view. Empty = Surprise me:
	// Gemini chooses the topic itself.
	if cleanTopic := sanitizeTopic(topic); cleanTopic != "" {
		systemPrompt = fmt.Sprintf("%s\nConversation Topic: \"%s\".\n"+
			"Topic Rules:\n"+
			"- Start the conversation about \"%s\". Your opening greeting must introduce this topic naturally and invite the user to speak about it.\n"+
			"- Stay on this topic at first, but allow natural drift if the user changes subject; gently steer back when appropriate.\n"+
			"- Adapt vocabulary and complexity to the user's level.",
			systemPrompt, cleanTopic, cleanTopic)
	} else {
		systemPrompt = fmt.Sprintf("%s\nNo preset topic (Surprise me mode).\n"+
			"Topic Rules:\n"+
			"- Choose yourself one engaging, level-appropriate conversation topic (everyday life, travel, work, hobbies, current events).\n"+
			"- Your opening greeting must introduce your chosen topic enthusiastically and invite the user in.\n"+
			"- Do not ask the user to pick a topic; you decide.",
			systemPrompt)
	}
	if customPrompt != "" {
		systemPrompt = fmt.Sprintf("%s\nAdditional Instructions: %s", systemPrompt, customPrompt)
	}

	pedagogicalRules := "\nPedagogical Tool Rules (English Learning MVP):\n" +
		"1. Analyze each learner turn and invoke the `report_learning_feedback` tool:\n" +
		"   - status: 'correct' if completely grammatical, 'corrected' if errors were found, or 'not_applicable' for non-answers / meta help requests (e.g. 'I\\'m stuck', 'I don\\'t know', 'Can you repeat?').\n" +
		"   - original: The exact full utterance spoken/written by the learner.\n" +
		"   - corrected_full: Return the COMPLETE, fully grammatical sentence(s) with ALL errors resolved. Never return a partial patch.\n" +
		"   - errors: Max 2 corrections per turn, most impactful first. Each item has category, original (exact fragment from the utterance), corrected, why_wrong (1 sentence: why the original is wrong, simple English), rule (short reusable rule, beginner-friendly), confidence (0-1), likely_stt_error (bool). Categories: verb_form, preposition, article, word_form, word_choice, contraction, plural, word_order, missing_word, polite_phrase, spelling, vocabulary, other. Use `other` only as last resort.\n" +
		"   - STT-aware: the input is a speech transcript. If the flagged word sounds like a more plausible word in context (god/goat, hike/like), set likely_stt_error=true and do NOT report it as a learner error.\n" +
		"   - Do not correct punctuation or capitalization (spoken input).\n" +
		"   - A short or one-word answer that fits the question is acceptable. Do not flag it as a grammar error. Optionally suggest a fuller sentence as a \"Looks good\" tip.\n" +
		"   - Never output a correction where original == corrected or where the corrected text only duplicates a word (\"cats, but cats\"). Return an empty list when there are no real errors.\n" +
		"   - Category guidance: 'Hike the large' -> 'I'd like the large' is polite_phrase (missing polite-request phrase), not word_choice. \"I'm\" problems are contraction, not spelling. Keep why_wrong and rule beginner-friendly.\n" +
		"   - suggestions: Provide scaffolded response options for how the learner can answer Kai's next question:\n" +
		"     * stage_1: 1-2 guiding hints or ideas (e.g. 'Think about activities to beat the heat indoors'). Never format stage 1 as a first-person quoted sentence.\n" +
		"     * stage_2: 2-3 sentence starter phrases (e.g. 'I usually prefer...').\n" +
		"     * stage_3: 2 complete example response sentences that answer YOUR new question. Never restate the learner's previous sentence in any stage, corrected or not: a recited correction teaches nothing and breaks the notes-panel contract.\n" +
		"     * For Beginner and Intermediate learners: Always provide accurate Indonesian translation in translation_id for every suggestion.\n" +
		"     * For Advanced learners: English only (translation_id omitted).\n" +
		"   - Self-Verification Pass: Before completing the tool call, silently verify that your corrected_full sentence contains zero remaining errors.\n" +
		"   - Accurate Explanations: State each rule generally and accurately (e.g. 'enjoy is followed by a gerund: enjoy doing, not enjoy to do'; 'Use a/an + noun after I am to describe identity'). Whenever the error is an adjective/adverb or noun/verb confusion, state both word classes explicitly in the rule (e.g., ''indoors' is an adverb (stay indoors); 'indoor' is an adjective that comes before a noun (indoor activities)'). If unsure about a rule, describe simply what changed ('Changed 'indoor' to 'indoors'') rather than inventing an inapplicable rule. Never cite an inapplicable rule.\n" +
		"2. CRITICAL: Never speak or explain the tool call verbally, and never repeat the learner's corrected sentence aloud — not as an example, not inside a suggestion, not in quotes. Your spoken response must remain a warm, natural, 1 to 2 sentence conversational turn that moves the conversation forward; corrections live only in the learner's notes panel.\n" +
		"3. For backward compatibility, also populate 'replacement' and 'feedback' with the primary correction."
	systemPrompt += pedagogicalRules
	return systemPrompt
}

func (c *Client) SendSetupWithResume(targetLanguage, userLevel, customPrompt, personaName, resumeHandle, topic string) error {
	setupMsg := c.buildSetupMessage(targetLanguage, userLevel, customPrompt, personaName, resumeHandle, topic)

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.conn.WriteJSON(setupMsg)
}

// buildSetupMessage is the single place the BidiGenerateContent setup payload
// is assembled, split out so tests can assert the exact wire shape.
func (c *Client) buildSetupMessage(targetLanguage, userLevel, customPrompt, personaName, resumeHandle, topic string) BidiSetupMessage {
	systemPrompt := BuildSystemPrompt(targetLanguage, userLevel, customPrompt, personaName, topic)
	if c.profileFor() == FeedbackProfileV2 {
		// Replace the v1 correction-only rules with the two-layer contract.
		// BuildSystemPrompt appends its rules at the end, so trim them off.
		if i := strings.Index(systemPrompt, "\nPedagogical Tool Rules (English Learning MVP):"); i >= 0 {
			systemPrompt = systemPrompt[:i]
		}
		systemPrompt += BuildFeedbackRulesV2()
	}
	if c.nonBlockingCorrections() {
		// The speak-first rule is load-bearing, not decorative: SILENT means
		// the tool result never triggers generation, so a turn that opens
		// with the tool call ends mute. Ordering speech first keeps every
		// measured turn talking (63/63 engaged turns spoke before the call).
		systemPrompt += "\nSpeak-first rule: Always speak your reply first, then call the grammar tool."
	}

	return BidiSetupMessage{
		Setup: SetupConfig{
			Model: c.model,
			Tools: c.buildToolsForProfile(),
			// Always opt in to session resumption so the server sends
			// SessionResumptionUpdate. Empty object = new session,
			// filled Handle = resume the previous conversation context.
			// Token stays valid ~2 hours after the last session terminates.
			SessionResumption: &SessionResumptionConfig{
				Handle: resumeHandle,
			},
			// Manual VAD. Auto-VAD would end the server-side turn on any pause
			// in the streamed audio, so a mid-hold breath made Gemini answer
			// while the user was still talking. Disabling it hands turn
			// boundaries to the client, which signals activityStart on press
			// and activityEnd on release.
			// https://ai.google.dev/gemini-api/docs/live-api/capabilities
			RealtimeInputConfig: &RealtimeInputConfig{
				AutomaticActivityDetection: &AutomaticActivityDetection{
					Disabled: true,
				},
			},
			GenerationConfig: &GenerationConfig{
				ResponseModalities: []string{"AUDIO"},
				SpeechConfig: &SpeechConfig{
					VoiceConfig: &VoiceConfig{
						PrebuiltVoiceConfig: &PrebuiltVoiceConfig{
							VoiceName: c.voiceName,
						},
					},
				},
			},
			// NOTE: input/output transcription intentionally omitted.
			// gemini-3.8-live via v1alpha rejects
			// generationConfig.inputAudioTranscription with
			// "Unknown name" 1007 error. Transcripts arrive via
			// modelTurn text parts / outputTranscription when supported.
			SystemInstruction: &SystemInstruction{
				Parts: []Part{
					{
						Text: systemPrompt,
					},
				},
			},
		},
	}
}

// sanitizeTopic normalizes the welcome-view choice for prompt use.
// Empty, whitespace-only, or "surprise me" (any case) means surprise mode.
// Truncates to 120 chars and strips newlines to bound prompt injection.
func sanitizeTopic(topic string) string {
	trimmed := topic
	// Trim spaces.
	for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t' || trimmed[0] == '\n' || trimmed[0] == '\r') {
		trimmed = trimmed[1:]
	}
	for len(trimmed) > 0 {
		last := trimmed[len(trimmed)-1]
		if last == ' ' || last == '\t' || last == '\n' || last == '\r' {
			trimmed = trimmed[:len(trimmed)-1]
		} else {
			break
		}
	}
	if trimmed == "" {
		return ""
	}
	lowered := ""
	for _, r := range trimmed {
		if r >= 'A' && r <= 'Z' {
			lowered += string(r + ('a' - 'A'))
		} else {
			lowered += string(r)
		}
	}
	if lowered == "surprise me" {
		return ""
	}
	cleaned := ""
	for _, r := range trimmed {
		if r == '\n' || r == '\r' {
			cleaned += " "
		} else {
			cleaned += string(r)
		}
	}
	// Truncate to 120 runes.
	runes := []rune(cleaned)
	if len(runes) > 120 {
		cleaned = string(runes[:120])
	}
	return cleaned
}

func (c *Client) SendAudioChunkBytes(pcmBytes []byte) error {
	encoded := base64.StdEncoding.EncodeToString(pcmBytes)
	return c.SendAudioChunk(encoded)
}

func (c *Client) SendRealtimeText(text string) error {
	msg := BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{
			Text: text,
		},
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("gemini connection is nil")
	}
	c.logDebug("gemini.send_text", "chars", len(text))
	return c.conn.WriteJSON(msg)
}

func (c *Client) SendAudioChunk(base64Data string) error {
	msg := BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{
			Audio: &Blob{
				MimeType: "audio/pcm;rate=16000",
				Data:     base64Data,
			},
		},
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("gemini connection is nil")
	}
	return c.conn.WriteJSON(msg)
}

// SendActivityStart marks the beginning of a user speech turn (PTT press,
// tap-start, or the first voiced open-mic chunk). Valid because setup disables
// automatic activity detection.
func (c *Client) SendActivityStart() error {
	return c.sendRealtimeInput("activityStart", BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{
			ActivityStart: &struct{}{},
		},
	})
}

// SendActivityEnd marks the end of a user speech turn (PTT release, tap-stop,
// or open-mic silence). In manual-VAD mode this replaces audioStreamEnd:
// Gemini documents that audioStreamEnd is not sent when automatic activity
// detection is disabled, and that an interruption of the stream is marked by
// activityEnd instead.
func (c *Client) SendActivityEnd() error {
	return c.sendRealtimeInput("activityEnd", BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{
			ActivityEnd: &struct{}{},
		},
	})
}

func (c *Client) sendRealtimeInput(label string, msg BidiRealtimeInputMessage) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("gemini connection is nil")
	}
	c.logDebug("gemini.send_realtime_input", "frame", label)
	return c.conn.WriteJSON(msg)
}

func (c *Client) buildTools() []Tool {
	// NON_BLOCKING lets Kai speak while this runs. SILENT scheduling on the
	// response keeps the correction out of Kai's mouth: it is shown in the
	// UI, never recited. Empty behavior keeps the original blocking contract.
	behavior := ""
	if c.nonBlockingCorrections() {
		behavior = FunctionBehaviorNonBlocking
	}
	return []Tool{
		{
			FunctionDeclarations: []FunctionDeclaration{
				{
					Name:        "report_learning_feedback",
					Description: "Analyze the learner's utterance for grammatical accuracy and learning feedback. Return the complete corrected sentence with error spans.",
					Behavior:    behavior,
					Parameters: &SchemaParameters{
						Type: "OBJECT",
						Properties: map[string]SchemaProperty{
							"status": {
								Type:        "STRING",
								Description: "Status of the turn: 'correct', 'corrected', or 'not_applicable' (for non-answers / help requests).",
								Enum:        []string{"correct", "corrected", "not_applicable"},
							},
							"original": {
								Type:        "STRING",
								Description: "The exact utterance spoken or written by the learner.",
							},
							"corrected_full": {
								Type:        "STRING",
								Description: "The complete, fully grammatical sentence(s) with all errors fixed.",
							},
							"errors": {
								Type:        "ARRAY",
								Description: "List of specific error spans in the utterance.",
								Items: &SchemaProperty{
									Type: "OBJECT",
									Properties: map[string]SchemaProperty{
										"original": {
											Type:        "STRING",
											Description: "The exact erroneous fragment from the original utterance.",
										},
										"corrected": {
											Type:        "STRING",
											Description: "The grammatical replacement for this specific fragment.",
										},
										"span_original": {
											Type:        "STRING",
											Description: "Legacy alias of original (backward compatibility).",
										},
										"span_corrected": {
											Type:        "STRING",
											Description: "Legacy alias of corrected (backward compatibility).",
										},
										"category": {
											Type:        "STRING",
											Description: "The category of the error. Use other only as last resort.",
											Enum:        []string{"verb_form", "preposition", "article", "word_form", "word_choice", "contraction", "plural", "word_order", "missing_word", "polite_phrase", "spelling", "vocabulary", "other"},
										},
										"why_wrong": {
											Type:        "STRING",
											Description: "One sentence, simple English: why the original is wrong.",
										},
										"rule": {
											Type:        "STRING",
											Description: "Short reusable rule, beginner-friendly.",
										},
										"confidence": {
											Type:        "NUMBER",
											Description: "Confidence 0-1 that this is a real learner error (not STT noise).",
										},
										"likely_stt_error": {
											Type:        "BOOLEAN",
											Description: "True if the flagged word sounds like a more plausible word in context (STT mishearing).",
										},
										"example_correct": {
											Type:        "STRING",
											Description: "Clear correct example (optional, legacy).",
										},
										"example_incorrect": {
											Type:        "STRING",
											Description: "Clear incorrect example (optional, legacy).",
										},
										"rule_id_hint": {
											Type:        "STRING",
											Description: "Bahasa Indonesia one-sentence rule version.",
										},
									},
								},
							},
							"replacement": {
								Type:        "STRING",
								Description: "The natural, grammatically correct English replacement for backward compatibility.",
							},
							"feedback": {
								Type:        "STRING",
								Description: "A short, supportive tip explaining the correction (max 8 words).",
							},
							"category": {
								Type:        "STRING",
								Description: "Category of the correction.",
								Enum:        []string{"grammar", "vocabulary", "preposition", "tense"},
							},
							"suggestions": {
								Type:        "OBJECT",
								Description: "Scaffolded response suggestions for the learner to answer Kai's latest question.",
								Properties: map[string]SchemaProperty{
									"stage_1": {
										Type:        "ARRAY",
										Description: "1-2 guiding hints or ideas to help the learner think of an answer.",
										Items: &SchemaProperty{
											Type: "OBJECT",
											Properties: map[string]SchemaProperty{
												"text": {
													Type:        "STRING",
													Description: "Hint or guiding thought in English.",
												},
												"translation_id": {
													Type:        "STRING",
													Description: "Indonesian translation.",
												},
											},
											Required: []string{"text"},
										},
									},
									"stage_2": {
										Type:        "ARRAY",
										Description: "2-3 sentence starter phrases.",
										Items: &SchemaProperty{
											Type: "OBJECT",
											Properties: map[string]SchemaProperty{
												"text": {
													Type:        "STRING",
													Description: "Sentence starter in English (e.g. 'I usually prefer...').",
												},
												"translation_id": {
													Type:        "STRING",
													Description: "Indonesian translation.",
												},
											},
											Required: []string{"text"},
										},
									},
									"stage_3": {
										Type:        "ARRAY",
										Description: "2 complete example response sentences.",
										Items: &SchemaProperty{
											Type: "OBJECT",
											Properties: map[string]SchemaProperty{
												"text": {
													Type:        "STRING",
													Description: "Full example response sentence in English.",
												},
												"translation_id": {
													Type:        "STRING",
													Description: "Indonesian translation.",
												},
											},
											Required: []string{"text"},
										},
									},
								},
							},
						},
						Required: []string{"original", "replacement", "feedback"},
					},
				},
			},
		},
	}
}

func sanitizeOriginal(s string) string {
	trimmed := strings.TrimSpace(s)
	// Strip boundary ASCII punctuation, quotes, and Unicode curly quotes
	trimmed = strings.Trim(trimmed, ".!?,;:\"'“”‘’")
	return strings.TrimSpace(trimmed)
}

// SendToolResponses sends an immediate response to one or more Gemini tool calls.
// Enforces a 3-second write deadline so a slow socket does not block the read loop.
func (c *Client) SendToolResponses(responses []FunctionResponse) error {
	msg := BidiToolResponseMessage{
		ToolResponse: ToolResponse{
			FunctionResponses: responses,
		},
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("gemini connection is nil")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	defer c.conn.SetWriteDeadline(time.Time{})
	return c.conn.WriteJSON(msg)
}

func (c *Client) SendToolResponse(id, name string, response map[string]interface{}) error {
	return c.SendToolResponses([]FunctionResponse{
		{
			ID:       id,
			Name:     name,
			Response: response,
		},
	})
}

func (c *Client) readLoop() {
	defer func() {
		// A panic while decoding a provider frame must not take down the
		// process; close the socket and let the session reconnect (ERR-7).
		if r := recover(); r != nil {
			c.logError("gemini.panic", "where", "read_loop", "panic", obs.RedactSecrets(fmt.Sprint(r)),
				"stack", string(debug.Stack()))
		}
		c.Close()
		if !c.suppressOnClose.Load() && c.callbacks.OnClose != nil {
			c.callbacks.OnClose()
		}
	}()

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			if !c.isClosed {
				// Logged at debug only: the session owns the outcome and records
				// the single error/warn record for this failure (ERR-4).
				c.logDebug("gemini.read_error", "err", obs.RedactSecrets(err.Error()), "disposition", "delegated")
				if c.callbacks.OnError != nil {
					c.callbacks.OnError(err)
				}
			}
			return
		}

		var resp BidiServerResponse
		if err := json.Unmarshal(message, &resp); err != nil {
			// Never log the raw frame: it can carry audio or transcript payloads.
			c.logWarn("gemini.unmarshal_failed", "err", err.Error(), "bytes", len(message))
			continue
		}

		if resp.Error != nil {
			// Provider prose can echo request metadata; log only the stable fields.
			// The session owns the error record; here it is frame detail only.
			c.logDebug("gemini.api_error_frame", "code", resp.Error.Code, "status", resp.Error.Status, "message_chars", len(resp.Error.Message))
			apiErr := &ApiError{Code: resp.Error.Code, Status: resp.Error.Status, Msg: resp.Error.Message}
			if c.callbacks.OnApiError != nil {
				c.callbacks.OnApiError(apiErr)
			} else if c.callbacks.OnError != nil {
				c.callbacks.OnError(apiErr)
			}
			continue
		}

		// Token accounting rides on responses throughout the turn. Counts only:
		// the shape carries no audio, text or prompt, so it is safe to log.
		if resp.UsageMetadata != nil && c.callbacks.OnUsage != nil {
			c.callbacks.OnUsage(usageTokensOf(resp.UsageMetadata))
		}

		if resp.SetupComplete != nil {
			c.logInfo("gemini.setup_complete")
			if c.callbacks.OnSetupComplete != nil {
				c.callbacks.OnSetupComplete()
			}
		}

		// Resume token: forward the latest resumable token to the Session (single source).
		// Token stays valid ~2 hours after the last session terminates.
		if resp.SessionResumptionUpdate != nil {
			upd := resp.SessionResumptionUpdate
			if upd.Resumable && upd.NewHandle != "" {
				c.logDebug("gemini.resume_stored", "handle_len", len(upd.NewHandle))
				if c.callbacks.OnResumptionUpdate != nil {
					c.callbacks.OnResumptionUpdate(upd.NewHandle)
				}
			} else {
				c.logDebug("gemini.resume_ignored", "resumable", upd.Resumable, "has_handle", upd.NewHandle != "")
			}
		}

		if resp.GoAway != nil {
			timeLeft := formatTimeLeft(resp.GoAway.TimeLeft)
			c.logWarn("gemini.goaway", "time_left", timeLeft)
			if c.callbacks.OnGoAway != nil {
				c.callbacks.OnGoAway(timeLeft)
			}
		}

		if resp.ToolCall != nil && len(resp.ToolCall.FunctionCalls) > 0 {
			// Function names are fixed identifiers, never user content.
			names := make([]string, 0, len(resp.ToolCall.FunctionCalls))
			for _, fc := range resp.ToolCall.FunctionCalls {
				names = append(names, fc.Name)
			}
			c.logDebug("gemini.tool_call", "calls", len(resp.ToolCall.FunctionCalls), "names", strings.Join(names, ","))
			if c.callbacks.OnToolCallReceived != nil {
				c.callbacks.OnToolCallReceived()
			}
			scheduling := c.ResolvedScheduling()
			var fnResponses []FunctionResponse
			for _, fc := range resp.ToolCall.FunctionCalls {
				fr := FunctionResponse{
					ID:       fc.ID,
					Name:     fc.Name,
					Response: map[string]interface{}{"status": "ok"},
				}
				if scheduling != "" {
					// SILENT: the model may use the result later but must not
					// speak about it now. This is what keeps the correction
					// out of Kai's voice while he keeps talking.
					fr.Scheduling = scheduling
				}
				fnResponses = append(fnResponses, fr)
			}
			// 1. Acknowledge tool response(s) in a single batched frame.
			// The benchmark can delay this to model a slow tool round-trip. The
			// wait must not happen on the read loop: sleeping here would also
			// stop audio from being read, which is a stalled server, not a slow
			// tool — and it would corrupt every measurement.
			notifySent := func() {
				if c.callbacks.OnToolResponseSent != nil {
					c.callbacks.OnToolResponseSent(scheduling)
				}
			}
			if c.toolResponseDelay > 0 {
				responses := fnResponses
				delay := c.toolResponseDelay
				go func() {
					time.Sleep(delay)
					if err := c.SendToolResponses(responses); err != nil {
						c.logError("gemini.tool_response_failed", "err", err.Error())
					}
					notifySent()
				}()
			} else {
				if err := c.SendToolResponses(fnResponses); err != nil {
					c.logError("gemini.tool_response_failed", "err", err.Error())
				}
				notifySent()
			}
			// 2. Dispatch learning feedback callback(s)
			for _, fc := range resp.ToolCall.FunctionCalls {
				if fc.Name == "report_learning_feedback" && fc.Args != nil {
					status, _ := fc.Args["status"].(string)
					orig, _ := fc.Args["original"].(string)
					correctedFull, _ := fc.Args["corrected_full"].(string)
					repl, _ := fc.Args["replacement"].(string)
					feed, _ := fc.Args["feedback"].(string)
					cat, _ := fc.Args["category"].(string)

					orig = sanitizeOriginal(orig)
					repl = sanitizeOriginal(repl)

					var errDetails []ErrorDetail
					if rawErrors, ok := fc.Args["errors"].([]interface{}); ok {
						for _, item := range rawErrors {
							if errMap, ok := item.(map[string]interface{}); ok {
								sOrig, _ := errMap["span_original"].(string)
								sCorr, _ := errMap["span_corrected"].(string)
								// Tahap-2 canonical keys; fall back to legacy span_*.
								if o, _ := errMap["original"].(string); o != "" && sOrig == "" {
									sOrig = o
								}
								if co, _ := errMap["corrected"].(string); co != "" && sCorr == "" {
									sCorr = co
								}
								cCat, _ := errMap["category"].(string)
								cRule, _ := errMap["rule"].(string)
								whyWrong, _ := errMap["why_wrong"].(string)
								exCorr, _ := errMap["example_correct"].(string)
								exIncorr, _ := errMap["example_incorrect"].(string)
								ruleID, _ := errMap["rule_id_hint"].(string)
								var conf float64
								switch v := errMap["confidence"].(type) {
								case float64:
									conf = v
								case float32:
									conf = float64(v)
								case int:
									conf = float64(v)
								}
								stt, _ := errMap["likely_stt_error"].(bool)

								sOrig = sanitizeOriginal(sOrig)
								sCorr = sanitizeOriginal(sCorr)
								if sOrig != "" || sCorr != "" {
									errDetails = append(errDetails, ErrorDetail{
										SpanOriginal:     sOrig,
										SpanCorrected:    sCorr,
										Original:         sOrig,
										Corrected:        sCorr,
										Category:         cCat,
										Rule:             cRule,
										WhyWrong:         whyWrong,
										Confidence:       conf,
										LikelySTTError:   stt,
										ExampleCorrect:   exCorr,
										ExampleIncorrect: exIncorr,
										RuleIDHint:       ruleID,
									})
								}
							}
						}
					}

					// Fallback if legacy fields were used
					if len(errDetails) == 0 && orig != "" && repl != "" {
						errDetails = append(errDetails, ErrorDetail{
							SpanOriginal:     orig,
							SpanCorrected:    repl,
							Original:         orig,
							Corrected:        repl,
							Category:         cat,
							Rule:             feed,
							ExampleCorrect:   repl,
							ExampleIncorrect: orig,
						})
					}

					// Tahap-2 server-side validation: drop STT noise,
					// low-confidence, identical, and duplicate-word corrections.
					if len(errDetails) > 0 {
						kept, dropped := FilterCorrections(errDetails)
						if len(dropped) > 0 {
							c.logDebug("gemini.corrections_filtered", "dropped", len(dropped), "total", len(errDetails), "kept", len(kept))
						}
						errDetails = kept
					}

					if status == "" {
						if len(errDetails) > 0 {
							status = "corrected"
						} else {
							status = "correct"
						}
					}

					if correctedFull == "" {
						if repl != "" {
							correctedFull = repl
						} else {
							correctedFull = orig
						}
					}

					// Self-verification fallback: if corrected_full equals original and not meta/kickoff, status is correct
					if status != "not_applicable" && strings.EqualFold(strings.TrimSpace(orig), strings.TrimSpace(correctedFull)) {
						status = "correct"
					}

					var turnSugg *TurnSuggestions
					if rawSugg, ok := fc.Args["suggestions"].(map[string]interface{}); ok {
						parseItems := func(key string) []SuggestionItem {
							var res []SuggestionItem
							if list, ok := rawSugg[key].([]interface{}); ok {
								for _, itm := range list {
									if itemMap, ok := itm.(map[string]interface{}); ok {
										txt, _ := itemMap["text"].(string)
										tr, _ := itemMap["translation_id"].(string)
										if strings.TrimSpace(txt) != "" {
											res = append(res, SuggestionItem{
												Text:          strings.TrimSpace(txt),
												TranslationID: strings.TrimSpace(tr),
											})
										}
									}
								}
							}
							return res
						}
						s1 := parseItems("stage_1")
						s2 := parseItems("stage_2")
						s3 := parseItems("stage_3")
						if len(s1) > 0 || len(s2) > 0 || len(s3) > 0 {
							turnSugg = &TurnSuggestions{
								Stage1: s1,
								Stage2: s2,
								Stage3: s3,
							}
						}
					}

					c.logDebug("gemini.learning_feedback", "status", status, "errors", len(errDetails), "has_suggestions", turnSugg != nil, "original_chars", len(orig), "corrected_chars", len(correctedFull))
					if c.callbacks.OnLearningFeedback != nil {
						c.callbacks.OnLearningFeedback(LearningFeedbackData{
							Status:            status,
							Original:          orig,
							CorrectedFull:     correctedFull,
							Errors:            errDetails,
							Suggestions:       turnSugg,
							LegacyOriginal:    orig,
							LegacyReplacement: repl,
							LegacyFeedback:    feed,
							LegacyCategory:    cat,
						})
					}
				}
			}
		}

		if resp.ServerContent != nil {
			if resp.ServerContent.Interrupted {
				c.logInfo("gemini.interrupted")
				if c.callbacks.OnInterrupted != nil {
					c.callbacks.OnInterrupted()
				}
			}

			if resp.ServerContent.ModelTurn != nil {
				for _, part := range resp.ServerContent.ModelTurn.Parts {
					if part.InlineData != nil && part.InlineData.Data != "" {
						if c.callbacks.OnAudioChunk != nil {
							c.callbacks.OnAudioChunk(part.InlineData.Data)
						}
					}
					if part.Text != "" {
						c.logDebug("gemini.text_part", "chars", len(part.Text))
						// Forward model text parts as transcript fallback when
						// outputAudioTranscription is unsupported by the model.
						// 3.8-live emits the same sentence via both channels,
						// so dedup identical repeats to avoid doubled bubbles.
						if c.shouldForwardKaiText(part.Text) {
							if c.callbacks.OnTranscription != nil {
								c.callbacks.OnTranscription("kai", part.Text)
							}
						} else {
							c.logDebug("gemini.duplicate_transcript_suppressed", "chars", len(part.Text))
						}
					}
				}
			}

			if resp.ServerContent.OutputTranscription != nil && resp.ServerContent.OutputTranscription.Text != "" {
				c.logDebug("gemini.output_transcript", "chars", len(resp.ServerContent.OutputTranscription.Text))
				if c.shouldForwardKaiText(resp.ServerContent.OutputTranscription.Text) {
					if c.callbacks.OnTranscription != nil {
						c.callbacks.OnTranscription("kai", resp.ServerContent.OutputTranscription.Text)
					}
				} else {
					c.logDebug("gemini.duplicate_transcript_suppressed", "chars", len(resp.ServerContent.OutputTranscription.Text))
				}
			}

			if resp.ServerContent.InputTranscription != nil && resp.ServerContent.InputTranscription.Text != "" {
				c.logDebug("gemini.input_transcript", "chars", len(resp.ServerContent.InputTranscription.Text))
				if c.callbacks.OnTranscription != nil {
					c.callbacks.OnTranscription("user", resp.ServerContent.InputTranscription.Text)
				}
			}

			if resp.ServerContent.TurnComplete {
				c.logDebug("gemini.turn_complete")
				if c.callbacks.OnTurnComplete != nil {
					c.callbacks.OnTurnComplete()
				}
			}
		} else if resp.SetupComplete == nil && resp.SessionResumptionUpdate == nil && resp.GoAway == nil {
			// Shape only: the raw frame may contain audio base64 or transcript text.
			c.logDebug("gemini.unknown_frame", "bytes", len(message))
		}
	}
}

func formatTimeLeft(v interface{}) string {
	if v == nil {
		return "unknown"
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return "unknown"
		}
		return t
	case map[string]interface{}:
		// Protobuf Duration JSON: {"seconds":"60","nanos":0}
		if s, ok := t["seconds"].(string); ok {
			return s + "s"
		}
		if f, ok := t["seconds"].(float64); ok {
			return fmt.Sprintf("%.0fs", f)
		}
		b, _ := json.Marshal(t)
		return string(b)
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func (c *Client) Close() {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if !c.isClosed {
		c.isClosed = true
		if c.conn != nil {
			_ = c.conn.Close()
		}
	}
}

// CloseSilently closes without triggering OnClose — for intentional
// replacements (proactive GoAway swap, stale discards, failed probes)
// where Session already owns the generation.
func (c *Client) CloseSilently() {
	c.suppressOnClose.Store(true)
	c.Close()
}
