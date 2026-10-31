package session

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

type Session struct {
	clientConn    *websocket.Conn
	geminiClient  *gemini.Client
	cfg           *config.Config
	targetLang    string
	userLevel     string
	voiceName     string
	personaName   string
	topic         string
	clientMu      sync.Mutex
	isClosed      bool
	closeMu       sync.Mutex
	inChunkCount  int
	outChunkCount int

	// Resumption state: last token from SessionResumptionUpdate.
	// Used for transparent reconnect when Google resets the connection
	// (~10 minutes) without restarting context from scratch.
	resumeMu     sync.RWMutex
	resumeHandle string

	geminiMu       sync.Mutex
	firstSetupDone bool
	reconnectGen   int
}

func NewSession(clientConn *websocket.Conn, cfg *config.Config, targetLang, userLevel, voiceName, personaName, topic string) *Session {
	if targetLang == "" {
		targetLang = "English"
	}
	if userLevel == "" {
		userLevel = "Intermediate"
	}
	if !validVoice(voiceName) {
		voiceName = cfg.VoiceName
	}
	if !validPersona(personaName) {
		personaName = "Kai"
	}
	return &Session{
		clientConn:  clientConn,
		cfg:         cfg,
		targetLang:  targetLang,
		userLevel:   userLevel,
		voiceName:   voiceName,
		personaName: personaName,
		topic:       normalizeTopic(topic),
	}
}

// normalizeTopic maps empty / "surprise me" to surprise mode ("") and bounds length.
func normalizeTopic(topic string) string {
	trimmed := topic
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
	runes := []rune(cleaned)
	if len(runes) > 120 {
		cleaned = string(runes[:120])
	}
	return cleaned
}

func (s *Session) getResumeHandle() string {
	s.resumeMu.RLock()
	defer s.resumeMu.RUnlock()
	return s.resumeHandle
}

func (s *Session) setResumeHandle(h string) {
	if h == "" {
		return
	}
	s.resumeMu.Lock()
	s.resumeHandle = h
	s.resumeMu.Unlock()
}

func (s *Session) getGeminiClient() *gemini.Client {
	s.geminiMu.Lock()
	defer s.geminiMu.Unlock()
	return s.geminiClient
}

// Allowlist UI-facing options so a crafted ?voice=/persona= query cannot push
// an invalid prebuilt voice to Gemini or inject prompt text via persona.
func validVoice(v string) bool {
	switch v {
	case "Aoede", "Charon", "Fenrir", "Kore", "Puck":
		return true
	default:
		return false
	}
}

func validPersona(p string) bool {
	switch p {
	case "Kai", "Elena", "Kenji":
		return true
	default:
		return false
	}
}

func (s *Session) isSessionClosed() bool {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	return s.isClosed
}

// connectGemini opens a new connection to Gemini and sends setup.
// Empty resumeHandle = new session (still opt-in to resumption to receive a token);
// filled = continue the previous conversation context.
func (s *Session) connectGemini(callbacks gemini.ClientCallbacks, resumeHandle string) (*gemini.Client, error) {
	voice := s.voiceName
	if voice == "" {
		voice = s.cfg.VoiceName
	}
	client := gemini.NewClient(
		s.cfg.GeminiAPIKey,
		s.cfg.GeminiModel,
		voice,
		callbacks,
	)
	if err := client.Connect(); err != nil {
		return nil, err
	}
	setupLang, setupLevel := s.targetLang, s.userLevel
	if err := client.SendSetupWithResume(setupLang, setupLevel, "", s.personaName, resumeHandle, s.topic); err != nil {
		client.CloseSilently()
		return nil, err
	}
	return client, nil
}

// reconnectLoop is called when the Gemini connection drops outside user control
// (periodic server reset ~10 minutes, GoAway, network blip). The browser WS stays
// open; context is restored via the last token. Total failure -> error to FE.
func (s *Session) reconnectLoop(callbacks gemini.ClientCallbacks, gen int) {
	backoffs := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}
	for attempt, wait := range backoffs {
		if s.isSessionClosed() {
			return
		}
		// Skip reconnect if a newer connection has already won (e.g. proactive GoAway).
		s.geminiMu.Lock()
		currentGen := s.reconnectGen
		s.geminiMu.Unlock()
		if gen != currentGen {
			return
		}
		if attempt > 0 {
			time.Sleep(wait)
		} else {
			time.Sleep(time.Second)
		}
		if s.isSessionClosed() {
			return
		}
		s.geminiMu.Lock()
		if gen != s.reconnectGen {
			s.geminiMu.Unlock()
			return
		}
		s.geminiMu.Unlock()
		handle := s.getResumeHandle()
		if handle == "" {
			log.Println("[SESSION] No resumption handle — cannot resume, ending call")
			s.sendClientMessage(gemini.ServerMessage{Type: "error", Message: "Lost connection to Gemini with no resume token. Please restart the call."})
			s.Close()
			return
		}
		s.sendClientMessage(gemini.ServerMessage{
			Type:    "status",
			Status:  "reconnecting",
			Message: "Reconnecting to Kai without starting over...",
		})
		log.Printf("[SESSION] Reconnect attempt %d with resumption handle (len=%d)", attempt+1, len(handle))
		client, err := s.connectGemini(callbacks, handle)
		if err != nil {
			log.Printf("[SESSION] Reconnect attempt %d failed: %v", attempt+1, err)
			continue
		}
		s.geminiMu.Lock()
		// Generation already changed while we were waiting -> discard the stale connection.
		stale := gen != s.reconnectGen
		s.geminiMu.Unlock()
		if stale || s.isSessionClosed() {
			client.CloseSilently()
			return
		}
		s.geminiMu.Lock()
		if gen != s.reconnectGen {
			s.geminiMu.Unlock()
			client.CloseSilently()
			return
		}
		s.geminiClient = client
		s.geminiMu.Unlock()
		log.Printf("[SESSION] Gemini reconnected (attempt %d), context resumed", attempt+1)
		return
	}
	log.Println("[SESSION] Gemini reconnect exhausted, ending call")
	s.sendClientMessage(gemini.ServerMessage{Type: "error", Message: "Failed to reconnect to Gemini after several attempts. Please restart the call."})
	s.Close()
}

func (s *Session) Start() {
	defer s.Close()

	if s.cfg.GeminiAPIKey == "" {
		s.sendClientMessage(gemini.ServerMessage{
			Type:    "error",
			Message: "GEMINI_API_KEY is not configured on the server",
		})
		log.Println("[SESSION] Error: GEMINI_API_KEY is missing")
		return
	}

	connectedAt := time.Now()

	// Initialize Gemini Live client with callbacks
	// NOTE: var + assignment (not :=) so the OnClose/OnGoAway closures
	// can reference `callbacks` for reconnect.
	var callbacks gemini.ClientCallbacks
	callbacks = gemini.ClientCallbacks{
		OnSetupComplete: func() {
			s.geminiMu.Lock()
			isResume := s.firstSetupDone
			s.firstSetupDone = true
			s.geminiMu.Unlock()
			if isResume {
				log.Println("[SESSION] Gemini re-setup complete (context resumed, greeting skipped)")
				s.sendClientMessage(gemini.ServerMessage{
					Type:    "status",
					Status:  "listening",
					Message: "Kai reconnected — let's continue...",
				})
				return
			}
			connectedAt = time.Now()
			log.Printf("[SESSION] Gemini ready. Target: %s (%s), topic: %q. Kicking off conversation...", s.targetLang, s.userLevel, s.topic)
			s.sendClientMessage(gemini.ServerMessage{
				Type:    "status",
				Status:  "listening",
				Message: "Ready! Kai is listening...",
			})

			// Prompt Kai to initiate the greeting in the target language (new sessions only,
			// not resumed ones — so context does not restart from scratch).
			// Topic-aware: a preset welcome-view choice steers the opener;
			// surprise mode hands the topic choice fully to Gemini.
			var greetPrompt string
			if s.topic != "" {
				greetPrompt = "Greet me warmly in " + s.targetLang + " in one or two concise sentences to start our conversation practice about \"" + s.topic + "\". Introduce the topic naturally and invite me to speak about it. Also invoke report_learning_feedback (status='not_applicable', original='kickoff') to provide suggestions for how I can answer your greeting question."
			} else {
				greetPrompt = "Greet me warmly in " + s.targetLang + " in one or two concise sentences to start our conversation practice. Choose yourself one engaging topic suited to a " + s.userLevel + " learner, introduce it enthusiastically, and invite me to speak about it. Do not ask me to pick a topic. Also invoke report_learning_feedback (status='not_applicable', original='kickoff') to provide suggestions for how I can answer your greeting question."
			}
			if client := s.getGeminiClient(); client != nil {
				if err := client.SendRealtimeText(greetPrompt); err != nil {
					log.Printf("[SESSION] Error sending kickoff greeting: %v", err)
				}
			}
		},
		OnAudioChunk: func(data string) {
			s.outChunkCount++
			if s.outChunkCount%20 == 1 {
				log.Printf("[SESSION] Outgoing audio chunk #%d to client (%d bytes base64)", s.outChunkCount, len(data))
			}
			s.sendClientMessage(gemini.ServerMessage{
				Type: "audio",
				Data: data,
			})
		},
		OnTranscription: func(speaker, text string) {
			s.sendClientMessage(gemini.ServerMessage{
				Type:    "transcript",
				Message: text,
				Speaker: speaker,
			})
		},
		OnInterrupted: func() {
			log.Println("[SESSION] Received interruption from Gemini")
			s.sendClientMessage(gemini.ServerMessage{
				Type: "interrupted",
			})
		},
		OnTurnComplete: func() {
			log.Println("[SESSION] Gemini turn completed")
			s.sendClientMessage(gemini.ServerMessage{
				Type: "turn_complete",
			})
		},
		OnLearningFeedback: func(data gemini.LearningFeedbackData) {
			s.handleLearningFeedback(data)
		},
		OnError: func(err error) {
			log.Printf("[SESSION] Gemini error: %v", err)
			// A transport read error / disconnect is followed by OnClose, which triggers
			// a transparent reconnect — do not send a fatal error to the FE here.
			if s.getResumeHandle() == "" {
				s.sendClientMessage(gemini.ServerMessage{
					Type:    "error",
					Message: err.Error(),
				})
			}
		},
		OnApiError: func(err error) {
			log.Printf("[SESSION] Gemini API error: %v", err)
			s.sendClientMessage(gemini.ServerMessage{
				Type:    "error",
				Message: err.Error(),
			})
		},
		OnClose: func() {
			if s.isSessionClosed() {
				return
			}
			// Gemini connection dropped (periodic reset ~10 min / network),
			// but the browser is still connected -> resume, don't close the session.
			s.geminiMu.Lock()
			s.reconnectGen++
			gen := s.reconnectGen
			s.geminiMu.Unlock()
			log.Printf("[SESSION] Gemini connection closed, starting transparent resume (gen=%d)", gen)
			go s.reconnectLoop(callbacks, gen)
		},
		OnResumptionUpdate: func(newHandle string) {
			s.setResumeHandle(newHandle)
		},
		OnGoAway: func(timeLeft string) {
			log.Printf("[SESSION] GoAway warning (timeLeft=%s) — server will reset, preparing resume", timeLeft)
			s.sendClientMessage(gemini.ServerMessage{
				Type:    "status",
				Status:  "reconnecting",
				Message: "Kai is preparing a fresh connection (Google is about to reset the session)...",
			})
			// Reconnect proactively before the server disconnects to minimize the audio gap.
			// Bump the generation so OnClose from the old connection does not double-reconnect.
			if s.isSessionClosed() || s.getResumeHandle() == "" {
				return
			}
			s.geminiMu.Lock()
			s.reconnectGen++
			gen := s.reconnectGen
			old := s.geminiClient
			s.geminiMu.Unlock()
			go func() {
				time.Sleep(500 * time.Millisecond)
				if s.isSessionClosed() {
					return
				}
				s.geminiMu.Lock()
				if gen != s.reconnectGen {
					s.geminiMu.Unlock()
					return
				}
				s.geminiMu.Unlock()
				handle := s.getResumeHandle()
				if handle == "" {
					return
				}
				log.Println("[SESSION] Proactive GoAway resume: dialing new connection")
				client, err := s.connectGemini(callbacks, handle)
				if err != nil {
					log.Printf("[SESSION] Proactive GoAway resume failed: %v (falling back to reconnectLoop)", err)
					go s.reconnectLoop(callbacks, gen)
					return
				}
				s.geminiMu.Lock()
				stale := gen != s.reconnectGen
				s.geminiMu.Unlock()
				if stale || s.isSessionClosed() {
					client.CloseSilently()
					return
				}
				s.geminiMu.Lock()
				if gen != s.reconnectGen {
					s.geminiMu.Unlock()
					client.CloseSilently()
					return
				}
				if old != nil {
					old.CloseSilently()
				}
				s.geminiClient = client
				s.geminiMu.Unlock()
				log.Println("[SESSION] Proactive GoAway resume connected, context preserved")
			}()
		},
	}

	s.sendClientMessage(gemini.ServerMessage{
		Type:    "status",
		Status:  "connecting",
		Message: "Connecting to Gemini Live...",
	})

	client, err := s.connectGemini(callbacks, "")
	if err != nil {
		log.Printf("[SESSION] Failed to connect to Gemini: %v", err)
		s.sendClientMessage(gemini.ServerMessage{
			Type:    "error",
			Message: "Failed to connect to Gemini Live: " + err.Error(),
		})
		return
	}
	s.geminiMu.Lock()
	s.geminiClient = client
	s.geminiMu.Unlock()

	// Read loop from client
	for {
		msgType, message, err := s.clientConn.ReadMessage()
		if err != nil {
			if !s.isSessionClosed() {
				log.Printf("[SESSION] Client disconnected or read error: %v", err)
			}
			break
		}

		// Handle binary audio directly (raw Int16 PCM from AudioWorklet)
		// NOTE: no time-based drop guard here — PTT presses are explicit user
		// intent and must always be forwarded, even during the opening greeting.
		// Open-mic noise is handled client-side via noise gate + PTT gating.
		// Enforce max session lifetime to bound quota burn on stuck clients.
		if time.Since(connectedAt) > time.Duration(s.cfg.MaxSessionMins)*time.Minute {
			log.Printf("[SESSION] Max session lifetime reached, closing")
			s.sendClientMessage(gemini.ServerMessage{Type: "error", Message: "Session time limit reached"})
			break
		}

		if msgType == websocket.BinaryMessage {
			if len(message) > s.cfg.MaxAudioBytes {
				log.Printf("[SESSION] Dropped oversize audio chunk (%d bytes)", len(message))
				continue
			}
			s.inChunkCount++
			if s.inChunkCount%20 == 1 || s.inChunkCount <= 3 {
				log.Printf("[SESSION] Incoming mic chunk #%d (%d bytes, %.1fs since setup) forwarded to Gemini", s.inChunkCount, len(message), time.Since(connectedAt).Seconds())
			}
			if gc := s.getGeminiClient(); gc != nil {
				if err := gc.SendAudioChunkBytes(message); err != nil {
					log.Printf("[SESSION] Error forwarding audio bytes: %v", err)
				}
			}
			continue
		}

		// Handle JSON text messages
		if msgType == websocket.TextMessage {
			var clientMsg gemini.ClientMessage
			if err := json.Unmarshal(message, &clientMsg); err == nil {
				switch clientMsg.Type {
				case "text_chunk":
					if text, ok := clientMsg.Data["text"].(string); ok && text != "" {
						if len(text) > s.cfg.MaxTextLen {
							log.Printf("[SESSION] Dropped oversize text input (%d chars)", len(text))
							break
						}
						log.Printf("[SESSION] Client sent text input: %s", text)
						if gc := s.getGeminiClient(); gc != nil {
							_ = gc.SendRealtimeText(text)
						}
					}
				case "audio_chunk":
					if base64Str, ok := clientMsg.Data["data"].(string); ok && base64Str != "" {
						if len(base64Str) > s.cfg.MaxAudioBytes*2 {
							log.Printf("[SESSION] Dropped oversize base64 audio (%d chars)", len(base64Str))
							break
						}
						if gc := s.getGeminiClient(); gc != nil {
							_ = gc.SendAudioChunk(base64Str)
						}
					}
				case "turn_complete":
					log.Printf("[SESSION] PTT release after %d audio chunks (%.1fs since setup) -> audioStreamEnd", s.inChunkCount, time.Since(connectedAt).Seconds())
					if gc := s.getGeminiClient(); gc != nil {
						if err := gc.SendTurnComplete(); err != nil {
							log.Printf("[SESSION] Error sending audioStreamEnd: %v", err)
						}
					}
				case "turn_start":
					// Diagnostic only in auto-VAD mode. Do NOT send
					// activityStart here (only valid when automaticActivityDetection.disabled=true).
					log.Println("[SESSION] Speech start (turn_start)")
				case "interrupt":
					src := ""
					if clientMsg.Data != nil {
						if s2, ok := clientMsg.Data["source"].(string); ok {
							src = " source=" + s2
						}
					}
					log.Printf("[SESSION] User barge-in%s after %d chunks — streaming mic while AI speaks, Gemini will emit interrupted", src, s.inChunkCount)
				case "ping":
					s.sendClientMessage(gemini.ServerMessage{Type: "pong"})
				}
			} else {
				log.Printf("[SESSION] Failed to unmarshal client JSON: %v", err)
			}
		}
	}
}

func (s *Session) handleLearningFeedback(data gemini.LearningFeedbackData) {
	log.Printf("[SESSION] Forwarding learning feedback to client: status=%q original=%q corrected_full=%q errors=%d suggestions=%v",
		data.Status, data.Original, data.CorrectedFull, len(data.Errors), data.Suggestions != nil)
	s.sendClientMessage(gemini.ServerMessage{
		Type:          "learning_feedback",
		Status:        data.Status,
		Original:      data.Original,
		CorrectedFull: data.CorrectedFull,
		Errors:        data.Errors,
		Suggestions:   data.Suggestions,
		Correction: &gemini.CorrectionDetail{
			Original:    data.LegacyOriginal,
			Replacement: data.LegacyReplacement,
		},
		Feedback: data.LegacyFeedback,
	})
}

func (s *Session) sendClientMessage(msg gemini.ServerMessage) {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.isSessionClosed() || s.clientConn == nil {
		return
	}
	if err := s.clientConn.WriteJSON(msg); err != nil {
		log.Printf("[SESSION] Failed to send message to client: %v", err)
	}
}

func (s *Session) Close() {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if !s.isClosed {
		s.isClosed = true
		s.geminiMu.Lock()
		gc := s.geminiClient
		s.geminiClient = nil
		s.reconnectGen++
		s.geminiMu.Unlock()
		if gc != nil {
			gc.CloseSilently()
		}
		if s.clientConn != nil {
			_ = s.clientConn.Close()
		}
		log.Println("[SESSION] Session closed cleanly")
	}
}
