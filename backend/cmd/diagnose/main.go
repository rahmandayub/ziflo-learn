package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
)

func main() {
	// Raw frames can contain audio and transcript payloads. They are opt-in:
	// the default report is shapes and timings only (DEBUGGING-STANDARDS DIA-3).
	verbose := flag.Bool("verbose", false, "print raw payloads (may contain audio/transcript data)")
	flag.Parse()

	_ = godotenv.Load()

	apiKey := os.Getenv("GEMINI_API_KEY")
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = "gemini-3.8-live"
	}
	formattedModel := model
	if len(model) < 7 || model[:7] != "models/" {
		formattedModel = "models/" + model
	}

	log.Printf("Connecting to Gemini Live API with model: %s", formattedModel)

	endpoint := fmt.Sprintf(
		"wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key=%s",
		url.QueryEscape(apiKey),
	)

	conn, resp, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if err != nil {
		if resp != nil {
			log.Fatalf("Handshake failed with HTTP %d: %v", resp.StatusCode, err)
		}
		log.Fatalf("Dial failed: %v", err)
	}
	defer conn.Close()

	log.Println("WebSocket connected! Sending setup message...")

	setupMsg := map[string]interface{}{
		"setup": map[string]interface{}{
			"model": formattedModel,
			"generationConfig": map[string]interface{}{
				"responseModalities": []string{"AUDIO"},
				"speechConfig": map[string]interface{}{
					"voiceConfig": map[string]interface{}{
						"prebuiltVoiceConfig": map[string]interface{}{
							"voiceName": "Aoede",
						},
					},
				},
			},
			"systemInstruction": map[string]interface{}{
				"parts": []map[string]interface{}{
					{"text": "You are Kai, an English tutor. Say hello!"},
				},
			},
		},
	}

	setupBytes, _ := json.Marshal(setupMsg)
	log.Printf("Sending setup (%d bytes)", len(setupBytes))
	if *verbose {
		// log-safe: raw payload, opt-in behind --verbose (DIA-3).
		log.Printf("setup payload: %s", string(setupBytes))
	}
	if err := conn.WriteMessage(websocket.TextMessage, setupBytes); err != nil {
		log.Fatalf("Failed to write setup: %v", err)
	}

	// Read first response (e.g. setupComplete or error)
	go func() {
		for {
			msgType, msg, err := conn.ReadMessage()
			if err != nil {
				log.Printf("Read error: %v", err)
				return
			}
			if *verbose {
				// log-safe: raw frame, opt-in behind --verbose (DIA-3).
				log.Printf("[RAW RECV (type %d)]: %s", msgType, string(msg))
			} else {
				log.Printf("[RECV (type %d)]: %d bytes", msgType, len(msg))
			}
		}
	}()

	// Wait 2 seconds
	time.Sleep(2 * time.Second)

	// Send realtime text prompt
	log.Println("Sending realtime text greeting prompt...")
	promptMsg := map[string]interface{}{
		"realtimeInput": map[string]interface{}{
			"text": "Hello Kai, can you hear me?",
		},
	}
	promptBytes, _ := json.Marshal(promptMsg)
	log.Printf("Sending prompt (%d bytes)", len(promptBytes))
	if *verbose {
		// log-safe: raw payload, opt-in behind --verbose (DIA-3).
		log.Printf("prompt payload: %s", string(promptBytes))
	}
	if err := conn.WriteMessage(websocket.TextMessage, promptBytes); err != nil {
		log.Fatalf("Failed to write prompt: %v", err)
	}

	// Also try sending clientContent
	time.Sleep(3 * time.Second)
	log.Println("Sending clientContent turn...")
	clientContentMsg := map[string]interface{}{
		"clientContent": map[string]interface{}{
			"turns": []map[string]interface{}{
				{
					"role": "user",
					"parts": []map[string]interface{}{
						{"text": "Hello Kai! Please speak to me."},
					},
				},
			},
			"turnComplete": true,
		},
	}
	ccBytes, _ := json.Marshal(clientContentMsg)
	log.Printf("Sending clientContent (%d bytes)", len(ccBytes))
	if *verbose {
		// log-safe: raw payload, opt-in behind --verbose (DIA-3).
		log.Printf("clientContent payload: %s", string(ccBytes))
	}
	_ = conn.WriteMessage(websocket.TextMessage, ccBytes)

	// Wait 5 seconds to observe responses
	time.Sleep(5 * time.Second)
	log.Println("Diagnosis complete.")
}
