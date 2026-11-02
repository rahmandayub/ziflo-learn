// Command latencybench measures the user-perceived response latency of a live
// conversation turn: from the moment the user's turn ends to the first audio
// byte from Kai, plus detection quality when driven from the audio corpus.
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
// Matrix mode: with -manifest, turns cycle the deterministic TTS corpus
// (20 error + 10 correct sentences), and every turn reports spoke, latency,
// tool-call, recall verdict and read-aloud — silent turns counted as
// failures, never dropped.
//
// Usage:
//
//	go run ./cmd/latencybench -turns 30 -manifest ../tools/correction-bench/audio/manifest.json -label ref-blocking
//	go run ./cmd/latencybench -turns 30 -manifest ../tools/correction-bench/audio/manifest.json -mode nonblocking -label C-nonblocking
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
	"ziflo/backend/internal/benchkit"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/session"
)

// frame is one message from the session. Content-bearing fields are decoded
// for verdicts but never logged: transcript text stays out of the log.
type frame struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	TurnID  int    `json:"turn_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Speaker string `json:"speaker"`
}

// sample is one measured turn. Silent turns keep timeout-range latencies so
// medians count them as failures instead of dropping them.
type sample struct {
	idx          int
	wantErr      string
	category     string
	firstAudioMS int64
	toolCallMS   int64 // turn_complete -> learning_feedback (0 when none arrived)
	hadAudio     bool
	hadToolCall  bool
	turnClosed   bool
	silent       bool
	reported     bool
	matched      bool
	falsePos     bool
	readAloud    bool
	kaiChars     int
	// Bench-local outcome flags for the retry policy below. Never logged.
	serverError bool
	retried     bool
}

// retryBackoff is the TPM-limit backoff: the provider asked us to slow down,
// so a failed turn waits out (most of) a minute window and tries once more.
// Exactly one retry per turn; the sample size stays fixed (retries overwrite,
// never append).
const retryBackoff = 60 * time.Second

func main() {
	turns := flag.Int("turns", 30, "number of turns to measure")
	audioPath := flag.String("audio", "", "16kHz mono s16le PCM file used as the user's speech (legacy single-file mode)")
	manifestPath := flag.String("manifest", "", "fixture manifest: turns cycle audio files from this corpus with recall verdicts")
	delay := flag.Duration("delay", 0, "artificial tool-acknowledgement delay (0 = production)")
	mode := flag.String("mode", "blocking", "correction path: blocking (default) | nonblocking (speak-first SILENT contract)")
	label := flag.String("label", "run", "label for this run")
	timeout := flag.Duration("timeout", 20*time.Second, "per-turn timeout")
	graceFlag := flag.Duration("grace", 4*time.Second, "wait after turn_complete for late audio/correction before closing the sample")
	tpmBudget := flag.Int("tpm-budget", 15000, "tokens-per-minute budget shared by the run; turns wait when it is spent")
	tpmPerTurn := flag.Int("tpm-per-turn", 0, "estimated tokens per turn (0 = auto: 4000)")
	flag.Parse()

	if *audioPath == "" && *manifestPath == "" {
		log.Fatal("one of -audio or -manifest is required")
	}
	var entries []benchkit.Entry
	singlePCM := []byte(nil)
	if *manifestPath != "" {
		var err error
		entries, err = benchkit.LoadManifest(*manifestPath)
		if err != nil {
			log.Fatalf("load manifest: %v", err)
		}
		if len(entries) == 0 {
			log.Fatal("manifest has no entries")
		}
	} else {
		var err error
		singlePCM, err = os.ReadFile(*audioPath)
		if err != nil {
			log.Fatalf("read audio: %v", err)
		}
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

	grace := *graceFlag
	// TPM-aware pacing: the provider limits tokens per minute, not calls.
	// Every turn spends its estimate before starting (and before each retry),
	// so a paced run stays inside the budget instead of tripping 429s.
	perTurn := *tpmPerTurn
	if perTurn <= 0 {
		perTurn = benchkit.EstimateLiveTurnTokens
	}
	pacer := benchkit.NewTokenPacer(*tpmBudget)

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
	type rawFrame struct {
		data []byte
	}
	frames := make(chan []byte, 512)
	go func() {
		for {
			_, data, err := browser.ReadMessage()
			if err != nil {
				close(frames)
				return
			}
			var probe map[string]any
			if err := json.Unmarshal(data, &probe); err == nil {
				// log-safe: frame shape only, never the payload.
				if os.Getenv("BENCH_DEBUG") != "" {
					t, _ := probe["type"].(string)
					log.Printf("frame type=%s bytes=%d", t, len(data))
				}
				frames <- data
			} else if os.Getenv("BENCH_DEBUG") != "" {
				log.Printf("undecodable frame (%d bytes): %v", len(data), err)
			}
		}
	}()
	_ = rawFrame{}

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
	waitForQuiet(frames, 2*time.Second, 15*time.Second)

	// One unmeasured warm-up turn (the last corpus entry, a correct sentence):
	// the first measured turn must not pay the session cold-start cost, and
	// every cell must pay it identically. It uses an out-of-band id far above
	// the measured range so the server's adopted turn ids can never collide
	// with a measured turn's (a collision would misattribute the warm-up's
	// audio and correction to turn 1).
	if *manifestPath != "" {
		warm := entries[len(entries)-1]
		pcm, err := os.ReadFile(manifestSibling(*manifestPath, warm.File))
		if err != nil {
			log.Fatalf("read warm-up fixture: %v", err)
		}
		drainTail(frames, 500*time.Millisecond)
		pacer.Wait(perTurn)
		_ = runTurn(browser, frames, pcm, 9999, warm.WantErr, warm.Category, *timeout, grace)
		waitForQuiet(frames, 2*time.Second, 20*time.Second)
	}

	n := *turns
	results := make([]sample, 0, n)
	failedQuiet := 0
	retries := 0
	for i := 1; i <= n; i++ {
		var pcm []byte
		var wantErr, category string
		if *manifestPath != "" {
			e := entries[(i-1)%len(entries)]
			var err error
			base := e.File
			// Manifest paths are relative to the manifest file.
			pcm, err = os.ReadFile(manifestSibling(*manifestPath, base))
			if err != nil {
				log.Fatalf("read fixture %s: %v", base, err)
			}
			wantErr, category = e.WantErr, e.Category
		} else {
			pcm = singlePCM
		}
		// Clear only the previous reply's tail. runTurn waits for its own
		// correction, so a long drain here would eat the next turn's frames.
		drainTail(frames, 500*time.Millisecond)
		pacer.Wait(perTurn)
		s := runTurn(browser, frames, pcm, i, wantErr, category, *timeout, grace)
		// At most one retry per turn, and the sample size stays fixed: the
		// retry overwrites the same slot. A server error means the audio
		// path itself failed, so the whole turn is re-spoken after a 60s
		// TPM backoff.
		if s.serverError {
			fmt.Printf("turn %02d hit a server error; backing off 60s and retrying once\n", i)
			time.Sleep(retryBackoff)
			pacer.Wait(perTurn)
			s = runTurn(browser, frames, pcm, i, wantErr, category, *timeout, grace)
			s.retried = true
			retries++
		}
		results = append(results, s)
		fmt.Printf("turn %02d  first_audio=%s  tool=%s  verdict=%s%s%s\n",
			i, audioText(s), toolCallText(s), verdictMark(s), readAloudText(s), retriedText(s))
		// Pace on the reply, not the clock: starting the next turn while Kai
		// is still answering makes the server cancel the in-flight turn
		// (documented for blocking calls) and every later sample measures
		// barge-in chaos instead of turn latency. A mute turn has nothing
		// to wait for, so the quiet window passes through it quickly.
		waitForQuiet(frames, 2*time.Second, 20*time.Second)
		if !s.hadAudio && !s.hadToolCall {
			failedQuiet++
		} else {
			failedQuiet = 0
		}
		if failedQuiet >= 5 {
			fmt.Printf("circuit breaker: 5 consecutive turns with no audio and no correction — the session is likely dead, stopping early (%d/%d turns done)\n", i, n)
			break
		}
	}

	report(*label, *mode, *delay, results, retries)
}

func manifestSibling(manifest, base string) string {
	if idx := strings.LastIndex(manifest, "/"); idx >= 0 {
		return manifest[:idx+1] + base
	}
	return base
}

func audioText(s sample) string {
	if !s.hadAudio {
		return "SILENT"
	}
	return fmt.Sprintf("%dms", s.firstAudioMS)
}

func verdictMark(s sample) string {
	if s.wantErr == "" {
		if s.falsePos {
			return "FALSE+"
		}
		return "ok"
	}
	if s.matched {
		return "ok"
	}
	if s.reported {
		return "wrong-span"
	}
	return "MISS"
}

func readAloudText(s sample) string {
	if s.readAloud {
		return " READ-ALOUD"
	}
	return ""
}

func toolCallText(s sample) string {
	if !s.hadToolCall {
		return "none"
	}
	return fmt.Sprintf("%dms", s.toolCallMS)
}

// runTurn speaks one short turn and measures until Kai's first audio byte.
// The sample closes on turn_complete plus a grace window for late audio and
// the (possibly async) correction; anything still missing at the timeout is
// recorded as missing, never dropped.
func runTurn(ws *websocket.Conn, frames <-chan []byte, pcm []byte, turnID int, wantErr, category string, timeout, grace time.Duration) sample {
	out := sample{idx: turnID, wantErr: wantErr, category: category}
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

	var kaiText strings.Builder
	var corrArgs map[string]any
	var correctedFull string
	graceDeadline := time.Time{}

	deadline := time.After(timeout)
	for {
		// The sample closes grace after turn_complete: late audio or a late
		// async correction still lands, but a mute turn does not burn the
		// full timeout.
		if out.turnClosed && !graceDeadline.IsZero() && time.Now().After(graceDeadline) {
			break
		}
		select {
		case data, ok := <-frames:
			if !ok {
				// The socket died: close the sample instead of spinning.
				return finishSample(out, wantErr, kaiText.String(), originalOf(corrArgs), correctedFull, corrArgs, start, timeout)
			}
			var f frame
			if err := json.Unmarshal(data, &f); err != nil {
				continue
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
			case "transcript":
				// Kai's spoken words only; the learner's own echo is not
				// evidence of reading the correction aloud. Only lengths are
				// retained: transcript text never reaches any log.
				if f.Speaker == "kai" {
					kaiText.WriteString(f.Message)
					kaiText.WriteString(" ")
					out.kaiChars += len(f.Message)
				}
			case "learning_feedback":
				// Attribute by turn id. Without this, a correction for the
				// previous turn satisfies the wait and this turn's real
				// correction is left in the channel (and mis-read next time).
				if f.TurnID == turnID && !out.hadToolCall {
					out.hadToolCall = true
					out.toolCallMS = time.Since(start).Milliseconds()
					corrArgs = feedbackArgs(data)
					if cf, _ := corrArgs["corrected_full"].(string); cf != "" {
						correctedFull = cf
					}
				}
			case "turn_complete":
				// The turn closed. Audio and (in async mode) the correction
				// may still be in flight; the grace window below collects
				// them without burning the full timeout on mute turns.
				if !out.turnClosed {
					out.turnClosed = true
					graceDeadline = time.Now().Add(grace)
				}
			case "error":
				log.Printf("server error code=%s", f.Code)
				out.serverError = true
				return finishSample(out, wantErr, kaiText.String(), originalOf(corrArgs), correctedFull, corrArgs, start, timeout)
			}
		case <-deadline:
			return finishSample(out, wantErr, kaiText.String(), originalOf(corrArgs), correctedFull, corrArgs, start, timeout)
		}
	}
	return finishSample(out, wantErr, kaiText.String(), originalOf(corrArgs), correctedFull, corrArgs, start, timeout)
}

// finishSample stamps timeout-range latencies on silent turns and classifies
// the correction, so every turn counts exactly once.
func finishSample(out sample, wantErr, kaiText, original, correctedFull string, corrArgs map[string]any, start time.Time, timeout time.Duration) sample {
	if !out.hadAudio {
		out.firstAudioMS = timeout.Milliseconds()
		out.silent = true
	}
	if corrArgs != nil {
		reported, matched, falsePos := benchkit.Verdict(corrArgs, wantErr)
		out.reported, out.matched, out.falsePos = reported, matched, falsePos
	} else if wantErr != "" {
		out.reported, out.matched = false, false
	}
	out.readAloud = benchkit.ReadAloud(kaiText, original, correctedFull)
	return out
}

// retriedText marks samples that needed the one allowed retry.
func retriedText(s sample) string {
	if s.retried {
		return " RETRIED"
	}
	return ""
}

// originalOf reads the learner's exact utterance back out of the verdict
// args. Empty when no correction was reported.
func originalOf(args map[string]any) string {
	if args == nil {
		return ""
	}
	v, _ := args["original"].(string)
	return v
}

// feedbackArgs extracts the verdict fields from a learning_feedback frame
// without logging or retaining transcript text beyond this sample.
func feedbackArgs(data []byte) map[string]any {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	out := map[string]any{}
	if v, ok := raw["status"].(string); ok {
		out["status"] = v
	}
	if errs, ok := raw["errors"].([]any); ok {
		out["errors"] = errs
	}
	if v, ok := raw["original"].(string); ok {
		out["original"] = v
	}
	if v, ok := raw["corrected_full"].(string); ok {
		out["corrected_full"] = v
	}
	return out
}

func waitForStatus(frames <-chan []byte, want string, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		select {
		case data, ok := <-frames:
			if !ok {
				return false
			}
			var f frame
			if err := json.Unmarshal(data, &f); err != nil {
				continue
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

// drainTail clears trailing frames from the reply that just ended. Kept short:
// runTurn already waits for its own correction, so anything still arriving here
// belongs to the previous turn's audio, not to the next measurement.
func drainTail(frames <-chan []byte, max time.Duration) {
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

// waitForQuiet consumes frames until the reply goes quiet for `quiet` or
// `max` elapses, so the next turn starts after Kai finished — never on top
// of him. A mute turn produces nothing, so the quiet window passes through
// it immediately instead of burning the full budget.
func waitForQuiet(frames <-chan []byte, quiet, max time.Duration) {
	deadline := time.After(max)
	idle := time.NewTimer(quiet)
	defer idle.Stop()
	for {
		select {
		case _, ok := <-frames:
			if !ok {
				return
			}
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(quiet)
		case <-idle.C:
			return
		case <-deadline:
			return
		}
	}
}

func drainFor(frames <-chan []byte, d time.Duration) {
	deadline := time.After(d)
	for {
		select {
		case <-frames:
		case <-deadline:
			return
		}
	}
}

func report(label, mode string, delay time.Duration, results []sample, retries int) {
	if len(results) == 0 {
		fmt.Printf("\n%s: no samples\n", label)
		return
	}
	vals := make([]int64, 0, len(results))
	withTool := []int64{}
	withoutTool := []int64{}
	spoke, silentN, tool, matched, errCases, falsePos, okCases, readAloud := 0, 0, 0, 0, 0, 0, 0, 0
	for _, r := range results {
		vals = append(vals, r.firstAudioMS)
		if r.hadAudio {
			spoke++
		} else {
			silentN++
		}
		if r.hadToolCall {
			tool++
			withTool = append(withTool, r.firstAudioMS)
		} else {
			withoutTool = append(withoutTool, r.firstAudioMS)
		}
		if r.wantErr != "" {
			errCases++
			if r.matched {
				matched++
			}
		} else {
			okCases++
			if r.falsePos {
				falsePos++
			}
		}
		if r.readAloud {
			readAloud++
		}
	}
	sort.Slice(vals, func(i, j int) bool { return vals[i] < vals[j] })
	sort.Slice(withTool, func(i, j int) bool { return withTool[i] < withTool[j] })
	sort.Slice(withoutTool, func(i, j int) bool { return withoutTool[i] < withoutTool[j] })

	recall := 0.0
	if errCases > 0 {
		recall = 100 * float64(matched) / float64(errCases)
	}

	fmt.Printf("\n=== %s (mode %s tool delay %s) ===\n", label, mode, delay)
	fmt.Printf("samples          %d\n", len(vals))
	fmt.Printf("spoke            %d/%d (%.0f%%)\n", spoke, len(results), 100*float64(spoke)/float64(len(results)))
	fmt.Printf("silent turns     %d\n", silentN)
	fmt.Printf("median           %dms (silent counted at timeout)\n", percentile(vals, 50))
	fmt.Printf("p95              %dms (silent counted at timeout)\n", percentile(vals, 95))
	fmt.Printf("min / max        %dms / %dms\n", vals[0], vals[len(vals)-1])
	fmt.Printf("with-tool        %d turns, median %s\n", len(withTool), medianText(withTool))
	fmt.Printf("without-tool     %d turns, median %s\n", len(withoutTool), medianText(withoutTool))
	fmt.Printf("tool call seen   %d/%d\n", tool, len(results))
	fmt.Printf("recall           %d/%d (%.0f%%)\n", matched, errCases, recall)
	fmt.Printf("false positives  %d/%d correct sentences\n", falsePos, okCases)
	fmt.Printf("read aloud       %d/%d\n", readAloud, len(results))
	fmt.Printf("retries          %d (max one per turn, sample size fixed at %d)\n", retries, len(results))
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

func medianText(vals []int64) string {
	if len(vals) == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%dms", percentile(vals, 50))
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
