// Command latencybench measures the user-perceived response latency of a live
// conversation turn: from the moment the user's turn ends to the first audio
// byte from Kai.
//
// It drives the real session over a real WebSocket, exactly as the browser
// does (turn_start -> PCM chunks -> turn_complete), so the number it reports is
// the one the learner feels. Two conditions are compared:
//
//	normal  - the tool call is acknowledged immediately (production behaviour)
//	slow    - the tool acknowledgement is delayed, modelling a slow tool
//
// The point of the comparison is that correction delivery must not sit on the
// audio path: if it does, the slow condition drags the latency with it.
//
// Usage:
//
//	go run ./cmd/latencybench -turns 20 -audio ../tools/latency-bench/audio/turn1.pcm
//	go run ./cmd/latencybench -turns 20 -delay 3s -label slow
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/session"
)

// frame is one message from the session, decoded for the fields the
// benchmark watches.
type frame struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	TurnID  int    `json:"turn_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// sample is one measured turn.
type sample struct {
	firstAudioMS int64
	toolCallMS   int64 // turn_complete -> learning_feedback (0 when none arrived)
	hadAudio     bool
	hadToolCall  bool
	turnClosed   bool
}

func main() {
	turns := flag.Int("turns", 20, "number of turns to measure")
	audioPath := flag.String("audio", "", "16kHz mono s16le PCM file used as the user's speech")
	delay := flag.Duration("delay", 0, "artificial tool-acknowledgement delay (0 = production)")
	mode := flag.String("mode", "blocking", "correction path: blocking | nonblocking | sidecar")
	label := flag.String("label", "run", "label for this run")
	timeout := flag.Duration("timeout", 20*time.Second, "per-turn timeout")
	flag.Parse()

	if *audioPath == "" {
		log.Fatal("-audio is required")
	}
	pcm, err := os.ReadFile(*audioPath)
	if err != nil {
		log.Fatalf("read audio: %v", err)
	}

	_ = godotenv.Load()
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		log.Fatal("GEMINI_API_KEY is not set")
	}
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = "gemini-3.8-live"
	}
	if !strings.HasPrefix(model, "models/") {
		model = "models/" + model
	}

	cfg := &config.Config{
		GeminiAPIKey:   apiKey,
		GeminiModel:    model,
		VoiceName:      "Aoede",
		MaxTextLen:     500,
		MaxAudioBytes:  65536,
		MaxSessionMins: 30,
		CorrectionMode: *mode,
	}

	// A real browser-side socket, so the session runs its real read loop.
	// The session owns the SERVER side of the upgraded connection; the client
	// dials the test server and is the peer we read frames from.
	upgrader := websocket.Upgrader{}
	accepted := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		accepted <- conn
		// Hold the handler open; the session closes the socket when done.
		<-r.Context().Done()
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	browser, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		log.Fatalf("dial: %v", err)
	}
	defer browser.Close()
	serverConn := <-accepted

	// Read frames before starting the session: the first status arrives during
	// setup and would otherwise be missed by a late reader.
	frames := make(chan frame, 512)
	go func() {
		for {
			_, data, err := browser.ReadMessage()
			if err != nil {
				close(frames)
				return
			}
			var f frame
			if err := json.Unmarshal(data, &f); err == nil {
				// log-safe: frame shape only, never the payload.
				if os.Getenv("BENCH_DEBUG") != "" {
					log.Printf("frame type=%s bytes=%d", f.Type, len(data))
				}
				frames <- f
			} else if os.Getenv("BENCH_DEBUG") != "" {
				log.Printf("undecodable frame (%d bytes): %v", len(data), err)
			}
		}
	}()

	sess := session.NewSession(serverConn, cfg, "English", "Intermediate", "Aoede", "Kai", "")
	sess.SetToolResponseDelay(*delay)
	go sess.Start()
	defer sess.Close()

	// Wait for the session to become live, then let the greeting finish so it
	// does not overlap the first measured turn.
	if !waitForStatus(frames, "listening", 30*time.Second) {
		log.Fatal("session never became live")
	}
	drainFor(frames, 12*time.Second)

	results := make([]sample, 0, *turns)
	for i := 1; i <= *turns; i++ {
		// Clear only the previous reply's tail. runTurn waits for its own
		// correction, so a long drain here would eat the next turn's frames.
		drainTail(frames, 3*time.Second)
		s := runTurn(browser, frames, pcm, i, *timeout)
		if !s.hadAudio {
			log.Printf("turn %d: no audio (skipped) closed=%v tool=%v", i, s.turnClosed, s.hadToolCall)
			continue
		}
		results = append(results, s)
		fmt.Printf("turn %02d  first_audio=%4dms  tool_call=%s\n",
			i, s.firstAudioMS, toolCallText(s))
		// Small gap so turns do not overlap in the model's context.
		time.Sleep(700 * time.Millisecond)
	}

	report(*label, *mode, *delay, results)
}

func toolCallText(s sample) string {
	if !s.hadToolCall {
		return "none"
	}
	return fmt.Sprintf("%dms", s.toolCallMS)
}

// runTurn speaks one short turn and measures until Kai's first audio byte.
func runTurn(ws *websocket.Conn, frames <-chan frame, pcm []byte, turnID int, timeout time.Duration) sample {
	var out sample
	if err := ws.WriteJSON(map[string]any{"type": "turn_start", "turn_id": turnID}); err != nil {
		return out
	}
	// Stream the speech as 80ms chunks, like the AudioWorklet does.
	const chunk = 1280 * 2 // 1280 int16 samples
	for off := 0; off < len(pcm); off += chunk {
		end := off + chunk
		if end > len(pcm) {
			end = len(pcm)
		}
		if err := ws.WriteMessage(websocket.BinaryMessage, pcm[off:end]); err != nil {
			return out
		}
		time.Sleep(80 * time.Millisecond)
	}
	// Three silence chunks, exactly like sendTurnEnd.
	for i := 0; i < 3; i++ {
		_ = ws.WriteMessage(websocket.BinaryMessage, make([]byte, chunk))
	}
	// t0: the user's turn ends here.
	if err := ws.WriteJSON(map[string]any{"type": "turn_complete", "turn_id": turnID}); err != nil {
		return out
	}
	start := time.Now()

	deadline := time.After(timeout)
	for {
		// Both the latency sample and the tool-call observation are in: done.
		// A turn with no correction at all is bounded by the timeout, so a
		// missing tool call is still measured honestly.
		if out.hadAudio && out.turnClosed && out.hadToolCall {
			return out
		}
		select {
		case f, ok := <-frames:
			if !ok {
				return out
			}
			if os.Getenv("BENCH_DEBUG") != "" {
				log.Printf("runTurn got: %q (turn=%d)", f.Type, f.TurnID)
			}
			switch f.Type {
			case "audio", "":
				if !out.hadAudio {
					out.firstAudioMS = time.Since(start).Milliseconds()
					out.hadAudio = true
				}
			case "learning_feedback":
				// Attribute by turn id. Without this, a correction for the
				// previous turn satisfies the wait and this turn's real
				// correction is left in the channel (and mis-read next time).
				if f.TurnID == turnID && !out.hadToolCall {
					out.hadToolCall = true
					out.toolCallMS = time.Since(start).Milliseconds()
				}
			case "turn_complete":
				// The turn closed. Two things may still be in flight: the first
				// audio chunk, and the correction frame (which can arrive well
				// after turn_complete in async mode). Keep reading until both
				// are observed, or the per-turn timeout fires.
				out.turnClosed = true
			case "error":
				log.Printf("server error code=%s", f.Code)
				return out
			}
		case <-deadline:
			return out
		}
	}
}

func waitForStatus(frames <-chan frame, want string, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				return false
			}
			if f.Type == "status" && f.Status == want {
				return true
			}
			if f.Type == "error" {
				log.Printf("server error while waiting for %s code=%s", want, f.Code)
				return false
			}
		case <-deadline:
			return false
		}
	}
}

// waitForReplyEnd discards frames until the previous reply is over.
//
// A quiet window alone is not enough: in non-blocking mode Kai keeps talking
// across turns, so "no frames for 600ms" may never happen and leftover audio
// would be counted as the next turn's first byte (the bogus 0ms readings).
// Waiting for turn_complete and then a short tail is unambiguous.
// drainTail clears trailing frames from the reply that just ended. Kept short:
// runTurn already waits for its own correction, so anything still arriving here
// belongs to the previous turn's audio, not to the next measurement.
func drainTail(frames <-chan frame, max time.Duration) {
	deadline := time.After(max)
	for {
		select {
		case _, ok := <-frames:
			if !ok {
				return
			}
		case <-time.After(250 * time.Millisecond):
			return
		case <-deadline:
			return
		}
	}
}

func waitForReplyEnd(frames <-chan frame, max time.Duration) {
	deadline := time.After(max)
	sawComplete := false
	for {
		if sawComplete {
			// Reply closed; drain a short tail of trailing frames.
			tail := time.After(400 * time.Millisecond)
			for {
				select {
				case _, ok := <-frames:
					if !ok {
						return
					}
				case <-tail:
					return
				case <-deadline:
					return
				}
			}
		}
		select {
		case f, ok := <-frames:
			if !ok {
				return
			}
			if f.Type == "turn_complete" {
				sawComplete = true
			}
		case <-deadline:
			return
		}
	}
}

func drainFor(frames <-chan frame, d time.Duration) {
	deadline := time.After(d)
	for {
		select {
		case <-frames:
		case <-deadline:
			return
		}
	}
}

func report(label string, mode string, delay time.Duration, results []sample) {
	if len(results) == 0 {
		fmt.Printf("\n%s: no samples\n", label)
		return
	}
	vals := make([]int64, 0, len(results))
	tool := 0
	for _, r := range results {
		vals = append(vals, r.firstAudioMS)
		if r.hadToolCall {
			tool++
		}
	}
	sort.Slice(vals, func(i, j int) bool { return vals[i] < vals[j] })

	fmt.Printf("\n=== %s (mode %s, tool delay %s) ===\n", label, mode, delay)
	fmt.Printf("samples          %d\n", len(vals))
	fmt.Printf("median           %dms\n", percentile(vals, 50))
	fmt.Printf("p95              %dms\n", percentile(vals, 95))
	fmt.Printf("min / max        %dms / %dms\n", vals[0], vals[len(vals)-1])
	fmt.Printf("tool call seen   %d/%d\n", tool, len(results))
}

// percentile uses nearest-rank, which is what a small sample supports honestly.
func percentile(sorted []int64, p int) int64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := (p*len(sorted) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
