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
)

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
	OnLearningFeedback func(original, replacement, feedback, category string)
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
}

func NewClient(apiKey, model, voiceName string, callbacks ClientCallbacks) *Client {
	if model == "" {
		model = "models/gemini-3.8-live"
	}
	if voiceName == "" {
		voiceName = "Aoede"
	}
	return &Client{
		apiKey:    apiKey,
		model:     model,
		voiceName: voiceName,
		callbacks: callbacks,
	}
}

func (c *Client) Connect() error {
	endpoint := fmt.Sprintf(
		"wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key=%s",
		url.QueryEscape(c.apiKey),
	)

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

func (c *Client) SendSetupWithResume(targetLanguage, userLevel, customPrompt, personaName, resumeHandle, topic string) error {
	tutorName := personaName
	if tutorName == "" {
		tutorName = "Kai"
	}
	systemPrompt := "You are " + tutorName + ", a warm, patient, and encouraging native language tutor. " +
		"Your primary goal is to help the user practice speaking through natural conversation.\n" +
		"Rules:\n" +
		"1. Speak naturally with clear pronunciation and realistic conversational pacing.\n" +
		"2. Keep spoken responses concise (1 to 2 sentences) to encourage the user to speak more.\n" +
		"3. If the user makes a minor mistake, gently rephrase naturally in your response without making them feel bad.\n" +
		"4. Code-switching: When the learner speaks or types non-English words (such as Indonesian 'Iya, sama'), warmly acknowledge it and immediately offer the English equivalent in a supportive style (e.g., \"Nice! In English you could say: 'Me too.' Try saying it!\") and keep the conversation going smoothly."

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
		"1. If the user makes a clear mistake in English suited to their level, invoke the `report_learning_feedback` tool.\n" +
		"2. All feedback tips and replacement words must be in English.\n" +
		"3. At most ONE correction per turn: Focus only on the single most critical or high-impact mistake in the utterance to avoid cognitive overload.\n" +
		"4. CRITICAL: Never speak or explain the tool call verbally. Your spoken response must remain a warm, natural, 1 to 2 sentence conversational turn.\n" +
		"5. Do NOT call `report_learning_feedback` if the user's utterance is correct, informal but natural, or just short affirmations (e.g. 'yes', 'ok').\n" +
		"6. The `original` argument must match the exact word or phrase spoken/written by the user."
	systemPrompt += pedagogicalRules

	setupMsg := BidiSetupMessage{
		Setup: SetupConfig{
			Model: c.model,
			Tools: c.buildTools(),
			// Always opt in to session resumption so the server sends
			// SessionResumptionUpdate. Empty object = new session,
			// filled Handle = resume the previous conversation context.
			// Token stays valid ~2 hours after the last session terminates.
			SessionResumption: &SessionResumptionConfig{
				Handle: resumeHandle,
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

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.conn.WriteJSON(setupMsg)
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
	log.Printf("[GEMINI] Sending realtime text: %s", text)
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

// SendTurnComplete signals end-of-speech for Push-to-Talk.
// Modern Live API uses realtimeInput.audioStreamEnd, NOT clientContent.turnComplete.
func (c *Client) SendTurnComplete() error {
	msg := BidiRealtimeInputMessage{
		RealtimeInput: RealtimeInput{
			AudioStreamEnd: true,
		},
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("gemini connection is nil")
	}
	log.Println("[GEMINI] Sending audioStreamEnd: true (PTT release)")
	return c.conn.WriteJSON(msg)
}

func (c *Client) buildTools() []Tool {
	return []Tool{
		{
			FunctionDeclarations: []FunctionDeclaration{
				{
					Name:        "report_learning_feedback",
					Description: "Call this tool when the learner makes an English grammatical error, awkward phrasing, or vocabulary mistake. Do not call this tool if the learner's message is correct.",
					Parameters: &SchemaParameters{
						Type: "OBJECT",
						Properties: map[string]SchemaProperty{
							"original": {
								Type:        "STRING",
								Description: "The exact word or phrase from the user's message containing the error.",
							},
							"replacement": {
								Type:        "STRING",
								Description: "The natural, grammatically correct English replacement.",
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
		c.Close()
		if !c.suppressOnClose.Load() && c.callbacks.OnClose != nil {
			c.callbacks.OnClose()
		}
	}()

	for {
		_, message, err := c.conn.ReadMessage()
		if err != nil {
			if !c.isClosed {
				log.Printf("[GEMINI] Read error: %v", err)
				if c.callbacks.OnError != nil {
					c.callbacks.OnError(err)
				}
			}
			return
		}

		var resp BidiServerResponse
		if err := json.Unmarshal(message, &resp); err != nil {
			log.Printf("[GEMINI] Failed to unmarshal message: %v (raw: %s)", err, string(message))
			continue
		}

		if resp.Error != nil {
			log.Printf("[GEMINI ERROR] Code: %d, Message: %s, Status: %s", resp.Error.Code, resp.Error.Message, resp.Error.Status)
			apiErr := fmt.Errorf("gemini error (%d): %s", resp.Error.Code, resp.Error.Message)
			if c.callbacks.OnApiError != nil {
				c.callbacks.OnApiError(apiErr)
			} else if c.callbacks.OnError != nil {
				c.callbacks.OnError(apiErr)
			}
			continue
		}

		if resp.SetupComplete != nil {
			log.Println("[GEMINI] Setup completed successfully")
			if c.callbacks.OnSetupComplete != nil {
				c.callbacks.OnSetupComplete()
			}
		}

		// Resume token: forward the latest resumable token to the Session (single source).
		// Token stays valid ~2 hours after the last session terminates.
		if resp.SessionResumptionUpdate != nil {
			upd := resp.SessionResumptionUpdate
			if upd.Resumable && upd.NewHandle != "" {
				log.Printf("[GEMINI] SessionResumptionUpdate stored (len=%d)", len(upd.NewHandle))
				if c.callbacks.OnResumptionUpdate != nil {
					c.callbacks.OnResumptionUpdate(upd.NewHandle)
				}
			} else {
				log.Printf("[GEMINI] SessionResumptionUpdate ignored (resumable=%v, hasHandle=%v)",
					upd.Resumable, upd.NewHandle != "")
			}
		}

		if resp.GoAway != nil {
			timeLeft := formatTimeLeft(resp.GoAway.TimeLeft)
			log.Printf("[GEMINI] GoAway received, timeLeft=%s — reconnecting soon with stored handle", timeLeft)
			if c.callbacks.OnGoAway != nil {
				c.callbacks.OnGoAway(timeLeft)
			}
		}

		if resp.ToolCall != nil && len(resp.ToolCall.FunctionCalls) > 0 {
			log.Printf("[GEMINI] Tool call received: %d function call(s)", len(resp.ToolCall.FunctionCalls))
			var fnResponses []FunctionResponse
			for _, fc := range resp.ToolCall.FunctionCalls {
				fnResponses = append(fnResponses, FunctionResponse{
					ID:       fc.ID,
					Name:     fc.Name,
					Response: map[string]interface{}{"status": "ok"},
				})
			}
			// 1. Immediately acknowledge tool response(s) in a single batched frame
			if err := c.SendToolResponses(fnResponses); err != nil {
				log.Printf("[GEMINI ERROR] Failed to send tool responses: %v", err)
			}
			// 2. Dispatch learning feedback callback(s)
			for _, fc := range resp.ToolCall.FunctionCalls {
				if fc.Name == "report_learning_feedback" && fc.Args != nil {
					orig, _ := fc.Args["original"].(string)
					repl, _ := fc.Args["replacement"].(string)
					feed, _ := fc.Args["feedback"].(string)
					cat, _ := fc.Args["category"].(string)
					orig = sanitizeOriginal(orig)
					if orig != "" && repl != "" {
						log.Printf("[GEMINI LEARNING FEEDBACK] original=%q replacement=%q feedback=%q category=%q", orig, repl, feed, cat)
						if c.callbacks.OnLearningFeedback != nil {
							c.callbacks.OnLearningFeedback(orig, repl, feed, cat)
						}
					}
				}
			}
		}

		if resp.ServerContent != nil {
			if resp.ServerContent.Interrupted {
				log.Println("[GEMINI] Model generation was interrupted by user")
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
						log.Printf("[GEMINI TEXT] %s", part.Text)
						// Forward model text parts as transcript fallback when
						// outputAudioTranscription is unsupported by the model.
						if c.callbacks.OnTranscription != nil {
							c.callbacks.OnTranscription("kai", part.Text)
						}
					}
				}
			}

			if resp.ServerContent.OutputTranscription != nil && resp.ServerContent.OutputTranscription.Text != "" {
				log.Printf("[GEMINI SUBTITLE] %s", resp.ServerContent.OutputTranscription.Text)
				if c.callbacks.OnTranscription != nil {
					c.callbacks.OnTranscription("kai", resp.ServerContent.OutputTranscription.Text)
				}
			}

			if resp.ServerContent.InputTranscription != nil && resp.ServerContent.InputTranscription.Text != "" {
				log.Printf("[GEMINI INPUT] %s", resp.ServerContent.InputTranscription.Text)
				if c.callbacks.OnTranscription != nil {
					c.callbacks.OnTranscription("user", resp.ServerContent.InputTranscription.Text)
				}
			}

			if resp.ServerContent.TurnComplete {
				log.Println("[GEMINI] Turn complete")
				if c.callbacks.OnTurnComplete != nil {
					c.callbacks.OnTurnComplete()
				}
			}
		} else if resp.SetupComplete == nil && resp.SessionResumptionUpdate == nil && resp.GoAway == nil {
			log.Printf("[GEMINI RAW] %s", string(message))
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
