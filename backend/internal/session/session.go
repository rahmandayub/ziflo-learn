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
	clientMu      sync.Mutex
	isClosed      bool
	closeMu       sync.Mutex
	inChunkCount  int
	outChunkCount int
}

func NewSession(clientConn *websocket.Conn, cfg *config.Config, targetLang, userLevel string) *Session {
	if targetLang == "" {
		targetLang = "English"
	}
	if userLevel == "" {
		userLevel = "Intermediate"
	}
	return &Session{
		clientConn: clientConn,
		cfg:        cfg,
		targetLang: targetLang,
		userLevel:  userLevel,
	}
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
	callbacks := gemini.ClientCallbacks{
		OnSetupComplete: func() {
			connectedAt = time.Now()
			log.Printf("[SESSION] Gemini ready. Target: %s (%s). Kicking off conversation...", s.targetLang, s.userLevel)
			s.sendClientMessage(gemini.ServerMessage{
				Type:    "status",
				Status:  "listening",
				Message: "Ready! Kai is listening...",
			})

			// Prompt Kai to initiate greeting in target language
			greetPrompt := "Greet me warmly in " + s.targetLang + " in one concise sentence to start our conversation practice."
			if err := s.geminiClient.SendRealtimeText(greetPrompt); err != nil {
				log.Printf("[SESSION] Error sending kickoff greeting: %v", err)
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
		OnError: func(err error) {
			log.Printf("[SESSION] Gemini error: %v", err)
			s.sendClientMessage(gemini.ServerMessage{
				Type:    "error",
				Message: err.Error(),
			})
		},
		OnClose: func() {
			s.Close()
		},
	}

	s.geminiClient = gemini.NewClient(
		s.cfg.GeminiAPIKey,
		s.cfg.GeminiModel,
		s.cfg.VoiceName,
		callbacks,
	)

	s.sendClientMessage(gemini.ServerMessage{
		Type:    "status",
		Status:  "connecting",
		Message: "Connecting to Gemini Live...",
	})

	if err := s.geminiClient.Connect(); err != nil {
		log.Printf("[SESSION] Failed to connect to Gemini: %v", err)
		s.sendClientMessage(gemini.ServerMessage{
			Type:    "error",
			Message: "Failed to connect to Gemini Live: " + err.Error(),
		})
		return
	}

	// Send single setup message with configured language and proficiency level
	if err := s.geminiClient.SendSetup(s.targetLang, s.userLevel, ""); err != nil {
		log.Printf("[SESSION] Failed to send setup: %v", err)
		s.sendClientMessage(gemini.ServerMessage{
			Type:    "error",
			Message: "Failed to configure Gemini session: " + err.Error(),
		})
		return
	}

	// Read loop from client
	for {
		msgType, message, err := s.clientConn.ReadMessage()
		if err != nil {
			if !s.isClosed {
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
			if s.geminiClient != nil {
				if err := s.geminiClient.SendAudioChunkBytes(message); err != nil {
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
						_ = s.geminiClient.SendRealtimeText(text)
					}
				case "audio_chunk":
					if base64Str, ok := clientMsg.Data["data"].(string); ok && base64Str != "" {
						if len(base64Str) > s.cfg.MaxAudioBytes*2 {
							log.Printf("[SESSION] Dropped oversize base64 audio (%d chars)", len(base64Str))
							break
						}
						_ = s.geminiClient.SendAudioChunk(base64Str)
					}
				case "turn_complete":
					log.Printf("[SESSION] PTT release after %d audio chunks (%.1fs since setup) -> audioStreamEnd", s.inChunkCount, time.Since(connectedAt).Seconds())
					if s.geminiClient != nil {
						if err := s.geminiClient.SendTurnComplete(); err != nil {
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

func (s *Session) sendClientMessage(msg gemini.ServerMessage) {
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	if s.isClosed || s.clientConn == nil {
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
		if s.geminiClient != nil {
			s.geminiClient.Close()
		}
		if s.clientConn != nil {
			_ = s.clientConn.Close()
		}
		log.Println("[SESSION] Session closed cleanly")
	}
}
