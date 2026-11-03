// Command correctionbench measures detection quality per correction path.
//
// It sends a fixed set of utterances (20 with a known grammar error, 10
// correct) as AUDIO through the real Live API and reports, per utterance,
// whether Kai spoke, whether a correction was produced, whether it matched
// the known error, and whether Kai read the correction aloud.
//
// The utterances are deterministic TTS fixtures (tools/correction-bench/audio,
// synthesised by generate.sh from manifest.json), so every run and every
// repetition speaks the same sentences the same way. Text turns are not used:
// the silent-turn defect only reproduces with audio.
//
//	go run ./cmd/correctionbench -mode blocking
//	go run ./cmd/correctionbench -mode nonblocking
package main

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
	"ziflo/backend/internal/benchkit"
	"ziflo/backend/internal/gemini"
)

type result struct {
	entry        benchkit.Entry
	spoke        bool
	silent       bool
	firstAudioMS int64
	reported     bool // the path produced a correction record
	matched      bool // reported AND matched the known error
	falsePos     bool // a correct sentence that was reported as an error
	missed       bool // an error sentence with no report
	readAloud    bool // Kai spoke the correction aloud
	kaiChars     int
	toolSeen     bool
	latencyMS    int64
	detail       string
}

func main() {
	mode := flag.String("mode", "blocking", "correction path: blocking (default) | nonblocking (speak-first SILENT contract)")
	audioDir := flag.String("audio-dir", "../tools/correction-bench/audio", "directory with manifest.json and fixture PCM files")
	turns := flag.Int("turns", 0, "utterances to probe (0 = whole corpus)")
	tpmBudget := flag.Int("tpm-budget", 15000, "tokens-per-minute budget shared by the run; probes wait when it is spent")
	tpmPerProbe := flag.Int("tpm-per-probe", 0, "estimated tokens per probe (0 = auto: 4000)")
	timeout := flag.Duration("timeout", 25*time.Second, "per-utterance timeout")
	grace := flag.Duration("grace", 4*time.Second, "wait after turnComplete for late audio/correction")
	flag.Parse()

	entries, err := benchkit.LoadManifest(path.Join(*audioDir, "manifest.json"))
	if err != nil {
		log.Fatalf("load manifest: %v", err)
	}
	if *turns > 0 && *turns < len(entries) {
		entries = entries[:*turns]
	}

	_ = godotenv.Load()
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		log.Fatal("GEMINI_API_KEY is not set")
	}
	model, err := gemini.ValidateModel(os.Getenv("GEMINI_MODEL"))
	if err != nil {
		log.Fatalf("correctionbench: %v", err)
	}

	client, err := dialLive(apiKey, model, *mode)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer client.conn.Close()

	pacer := benchkit.NewTokenPacer(*tpmBudget)
	perProbe := *tpmPerProbe
	if perProbe <= 0 {
		perProbe = benchkit.EstimateLiveTurnTokens
	}

	results := make([]result, 0, len(entries))
	// One unmeasured warm-up probe so the first measured utterance does not
	// pay the connection cold-start cost. No turn ids exist on this path, so
	// attribution cannot collide; the quiet drain re-syncs the stream.
	warmPCM, err := os.ReadFile(path.Join(*audioDir, entries[len(entries)-1].File))
	if err != nil {
		log.Fatalf("read warm-up fixture: %v", err)
	}
	_ = probe(client, warmPCM, entries[len(entries)-1], *mode, 0, *timeout, *grace)
	drainQuiet(client, *mode, 2*time.Second, 20*time.Second)
	emptyStreak := 0
	for i, e := range entries {
		// A probe can kill the socket (timeout, provider reset). Reconnect so
		// one failure cannot invalidate every later measurement.
		if client == nil || client.conn == nil {
			client, err = dialLive(apiKey, model, *mode)
			if err != nil {
				log.Printf("reconnect failed at item %d: %v", i+1, err)
				results = append(results, result{entry: e, missed: e.WantErr != "", detail: "reconnect failed"})
				continue
			}
		}
		pcm, err := os.ReadFile(path.Join(*audioDir, e.File))
		if err != nil {
			log.Fatalf("read fixture %s: %v", e.File, err)
		}
		pacer.Wait(perProbe)
		r := probe(client, pcm, e, *mode, i+1, *timeout, *grace)
		if strings.Contains(r.detail, "i/o timeout") || strings.Contains(r.detail, "read:") {
			client = nil
		}
		results = append(results, r)
		mark := "ok"
		if r.missed {
			mark = "MISS"
		}
		if r.falsePos {
			mark = "FALSE+"
		}
		if r.reported && !r.matched && !r.falsePos {
			mark = "wrong-span"
		}
		if r.silent {
			mark += "/SILENT"
		}
		if r.readAloud {
			mark += "/READ-ALOUD"
		}
		fmt.Printf("%2d %-10s %-38s %s\n", i+1, mark, truncate(e.Text, 38), r.detail)
		// Pace on the reply, not the clock (see latencybench): the next
		// utterance must not start while the model is still answering.
		drainQuiet(client, *mode, 2*time.Second, 20*time.Second)
		if !r.spoke && !r.toolSeen {
			emptyStreak++
		} else {
			emptyStreak = 0
		}
		if emptyStreak >= 5 {
			fmt.Printf("circuit breaker: 5 consecutive empty probes — stopping early (%d/%d done)\n", i+1, len(entries))
			break
		}
	}

	summarise(*mode, results, *timeout)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// liveClient is a minimal Live connection for probing detection only.
type liveClient struct {
	conn *websocket.Conn
}

func baseInstruction() string {
	return "You are Kai, a warm English tutor. For EVERY learner turn, call report_learning_feedback with the learner's exact words, whether or not there is an error. Keep spoken replies to one short sentence and never speak the correction aloud."
}

func dialLive(apiKey, model, mode string) (*liveClient, error) {
	canonicalModel, err := gemini.ValidateModel(model)
	if err != nil {
		return nil, fmt.Errorf("dialLive: %w", err)
	}
	model = canonicalModel

	endpoint := fmt.Sprintf(gemini.LiveWSEndpoint, apiKey)
	if err := gemini.ValidateEndpoint(endpoint); err != nil {
		return nil, fmt.Errorf("dialLive: %w", err)
	}
	conn, _, err := websocket.DefaultDialer.Dial(endpoint, nil)
	if err != nil {
		return nil, err
	}
	tool := map[string]any{
		"name":        "report_learning_feedback",
		"description": "Analyze the learner's utterance for grammatical accuracy. Return the complete corrected sentence with error spans.",
		"parameters": map[string]any{
			"type": "OBJECT",
			"properties": map[string]any{
				"status":         map[string]any{"type": "STRING"},
				"original":       map[string]any{"type": "STRING"},
				"corrected_full": map[string]any{"type": "STRING"},
				"errors": map[string]any{
					"type": "ARRAY",
					"items": map[string]any{
						"type": "OBJECT",
						"properties": map[string]any{
							"original":  map[string]any{"type": "STRING"},
							"corrected": map[string]any{"type": "STRING"},
							"category":  map[string]any{"type": "STRING"},
							"rule":      map[string]any{"type": "STRING"},
						},
					},
				},
			},
			"required": []string{"original"},
		},
	}
	nonblocking := mode == "nonblocking"
	if nonblocking {
		tool["behavior"] = "NON_BLOCKING"
	}
	instruction := baseInstruction()
	if nonblocking {
		// The nonblocking contract is the speak-first SILENT contract: the
		// sentence rides with the mode unconditionally, exactly like the
		// product prompt, because SILENT without it mutes every turn.
		instruction += " Always speak your reply first, then call the grammar tool."
	}
	setup := map[string]any{"setup": map[string]any{
		"model":            model,
		"tools":            []any{map[string]any{"functionDeclarations": []any{tool}}},
		"generationConfig": map[string]any{"responseModalities": []string{"AUDIO"}},
		"systemInstruction": map[string]any{"parts": []any{map[string]any{
			"text": instruction,
		}}},
		"realtimeInputConfig": map[string]any{"automaticActivityDetection": map[string]any{"disabled": true}},
	}}
	if err := conn.WriteJSON(setup); err != nil {
		conn.Close()
		return nil, err
	}
	// Wait for setupComplete.
	conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			conn.Close()
			return nil, err
		}
		var f map[string]any
		json.Unmarshal(msg, &f)
		if _, ok := f["setupComplete"]; ok {
			break
		}
		if e, ok := f["error"]; ok {
			conn.Close()
			return nil, fmt.Errorf("setup error: %v", e)
		}
	}
	conn.SetReadDeadline(time.Time{})
	return &liveClient{conn: conn}, nil
}

// probe speaks one fixture as audio and collects speech, correction and
// turn end. Silent turns keep timeout-range latencies: they count as
// failures, never dropped.
func probe(c *liveClient, pcm []byte, u benchkit.Entry, mode string, n int, timeout, grace time.Duration) result {
	res := result{entry: u}

	schedUsed := ""
	if mode == "nonblocking" {
		schedUsed = "SILENT"
	}

	// One audio turn with manual-VAD boundaries, like the browser.
	if err := writeJSON(c, map[string]any{"realtimeInput": map[string]any{"activityStart": map[string]any{}}}); err != nil {
		res.detail = "write activityStart: " + err.Error()
		res.missed = u.WantErr != ""
		return res
	}
	const chunk = 1280 * 2
	for off := 0; off < len(pcm); off += chunk {
		end := off + chunk
		if end > len(pcm) {
			end = len(pcm)
		}
		if err := writeAudio(c, pcm[off:end]); err != nil {
			res.detail = "write audio: " + err.Error()
			res.missed = u.WantErr != ""
			return res
		}
		time.Sleep(80 * time.Millisecond)
	}
	for i := 0; i < 3; i++ {
		if err := writeAudio(c, make([]byte, chunk)); err != nil {
			break
		}
	}
	if err := writeJSON(c, map[string]any{"realtimeInput": map[string]any{"activityEnd": map[string]any{}}}); err != nil {
		res.detail = "write activityEnd: " + err.Error()
		res.missed = u.WantErr != ""
		return res
	}
	turnStart := time.Now()

	var kaiText strings.Builder
	var corrArgs map[string]any
	var correctedFull string
	turnClosed := false
	graceDeadline := time.Time{}

	deadline := time.After(timeout)
	for {
		if turnClosed && !graceDeadline.IsZero() && time.Now().After(graceDeadline) {
			break
		}
		select {
		case <-deadline:
			return finishProbe(res, u, kaiText.String(), correctedFull, corrArgs, turnStart, timeout)
		default:
		}

		c.conn.SetReadDeadline(time.Now().Add(timeout))
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			res.latencyMS = time.Since(turnStart).Milliseconds()
			res.detail = "read: " + err.Error()
			res.missed = u.WantErr != "" && !res.matched
			if !res.spoke {
				res.silent = true
				res.firstAudioMS = timeout.Milliseconds()
			}
			return res
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) != nil {
			continue
		}

		if tc, ok := f["toolCall"].(map[string]any); ok {
			if r, ok2 := takeToolCall(c, tc, u, schedUsed); ok2 {
				res.toolSeen = true
				corrArgs = r
				if cf, _ := r["corrected_full"].(string); cf != "" {
					correctedFull = cf
				}
			}
		}

		if sc, ok := f["serverContent"].(map[string]any); ok {
			if mt, ok := sc["modelTurn"].(map[string]any); ok {
				if parts, ok := mt["parts"].([]any); ok {
					for _, p := range parts {
						pm, _ := p.(map[string]any)
						if pm == nil {
							continue
						}
						if inline, ok := pm["inlineData"].(map[string]any); ok {
							if data, _ := inline["data"].(string); data != "" {
								if !res.spoke {
									res.spoke = true
									res.firstAudioMS = time.Since(turnStart).Milliseconds()
								}
							}
						}
						if text, _ := pm["text"].(string); text != "" {
							kaiText.WriteString(text)
							kaiText.WriteString(" ")
							res.kaiChars += len(text)
						}
					}
				}
			}
			if ot, ok := sc["outputTranscription"].(map[string]any); ok {
				if text, _ := ot["text"].(string); text != "" {
					kaiText.WriteString(text)
					kaiText.WriteString(" ")
					res.kaiChars += len(text)
				}
			}
			if done, _ := sc["turnComplete"].(bool); done {
				turnClosed = true
				if graceDeadline.IsZero() {
					graceDeadline = time.Now().Add(grace)
				}
				// A tool call for this turn can arrive AFTER turnComplete
				// (async path): the grace window above collects it. Only
				// stop early when every signal is already in.
				if res.spoke && res.toolSeen {
					return finishProbe(res, u, kaiText.String(), correctedFull, corrArgs, turnStart, timeout)
				}
			}
			if it, ok := sc["inputTranscription"].(map[string]any); ok {
				_ = it
			}
		}
	}
	return finishProbe(res, u, kaiText.String(), correctedFull, corrArgs, turnStart, timeout)
}

func finishProbe(res result, u benchkit.Entry, kaiText, correctedFull string, corrArgs map[string]any, turnStart time.Time, timeout time.Duration) result {
	if !res.spoke {
		res.silent = true
		res.firstAudioMS = timeout.Milliseconds()
	}
	if corrArgs != nil {
		reported, matched, falsePos := benchkit.Verdict(corrArgs, u.WantErr)
		res.reported, res.matched, res.falsePos = reported, matched, falsePos
		res.latencyMS = time.Since(turnStart).Milliseconds()
		res.detail = benchkit.Describe(corrArgs)
	} else {
		res.latencyMS = time.Since(turnStart).Milliseconds()
		res.missed = u.WantErr != ""
		if !res.missed {
			res.detail = "no report"
		}
	}
	if u.WantErr != "" && !res.matched {
		res.missed = true
	}
	original, _ := corrArgs["original"].(string)
	res.readAloud = benchkit.ReadAloud(kaiText, original, correctedFull)
	return res
}

// takeToolCall acknowledges a tool call with the resolved top-level
// scheduling and records its args for this probe's verdict.
func takeToolCall(c *liveClient, tc map[string]any, u benchkit.Entry, sched string) (map[string]any, bool) {
	calls, _ := tc["functionCalls"].([]any)
	for _, raw := range calls {
		fc, _ := raw.(map[string]any)
		if fc == nil || fc["name"] != "report_learning_feedback" {
			continue
		}
		fr := map[string]any{
			"id": fc["id"], "name": fc["name"], "response": map[string]any{"status": "ok"},
		}
		if sched != "" {
			// Top-level field: nesting it inside `response` is silently
			// ignored by the provider.
			fr["scheduling"] = sched
		}
		_ = writeJSON(c, map[string]any{"toolResponse": map[string]any{
			"functionResponses": []any{fr},
		}})
		args, _ := fc["args"].(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		return args, true
	}
	return nil, false
}

func writeJSON(c *liveClient, v any) error {
	return c.conn.WriteJSON(v)
}

func writeAudio(c *liveClient, pcm []byte) error {
	return c.conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{
		"audio": map[string]any{"mimeType": "audio/pcm;rate=16000", "data": base64.StdEncoding.EncodeToString(pcm)},
	}})
}

// drainQuiet reads until the model goes quiet for `quiet` or `max`
// elapses, so the next probe starts after the reply finished. Stray tool
// calls are acknowledged so the session keeps flowing.
func drainQuiet(c *liveClient, mode string, quiet, max time.Duration) {
	schedUsed := ""
	if mode == "nonblocking" {
		schedUsed = "SILENT"
	}
	end := time.Now().Add(max)
	for time.Now().Before(end) {
		c.conn.SetReadDeadline(time.Now().Add(quiet))
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			return // quiet (timeout) or dead socket; either way stop waiting
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		if tc, ok := f["toolCall"].(map[string]any); ok {
			takeToolCall(c, tc, benchkit.Entry{}, schedUsed)
		}
	}
}

func summarise(mode string, results []result, timeout time.Duration) {
	var errCases, okCases []result
	for _, r := range results {
		if r.entry.WantErr == "" {
			okCases = append(okCases, r)
		} else {
			errCases = append(errCases, r)
		}
	}
	caught := 0
	for _, r := range errCases {
		if r.matched {
			caught++
		}
	}
	falsePos := 0
	for _, r := range okCases {
		if r.falsePos {
			falsePos++
		}
	}
	spoke, silentN, tool, readAloud := 0, 0, 0, 0
	lat := make([]int64, 0, len(results))
	var withTool, withoutTool []int64
	for _, r := range results {
		lat = append(lat, r.firstAudioMS)
		if r.spoke {
			spoke++
		} else {
			silentN++
		}
		if r.toolSeen {
			tool++
			withTool = append(withTool, r.firstAudioMS)
		} else {
			withoutTool = append(withoutTool, r.firstAudioMS)
		}
		if r.readAloud {
			readAloud++
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	sort.Slice(withTool, func(i, j int) bool { return withTool[i] < withTool[j] })
	sort.Slice(withoutTool, func(i, j int) bool { return withoutTool[i] < withoutTool[j] })

	recall := 0.0
	if len(errCases) > 0 {
		recall = 100 * float64(caught) / float64(len(errCases))
	}
	fpRate := 0.0
	if len(okCases) > 0 {
		fpRate = 100 * float64(falsePos) / float64(len(okCases))
	}

	fmt.Printf("\n=== correctionbench %s ===\n", mode)
	fmt.Printf("spoke             %d/%d (%.0f%%)\n", spoke, len(results), 100*float64(spoke)/float64(len(results)))
	fmt.Printf("silent turns      %d\n", silentN)
	if len(lat) > 0 {
		fmt.Printf("first audio       median %dms, p95 %dms (silent counted at timeout %dms)\n",
			lat[len(lat)/2], lat[len(lat)*95/100], timeout.Milliseconds())
	}
	fmt.Printf("with-tool         %d turns, median %s\n", len(withTool), medianText(withTool))
	fmt.Printf("without-tool      %d turns, median %s\n", len(withoutTool), medianText(withoutTool))
	fmt.Printf("tool call seen    %d/%d\n", tool, len(results))
	fmt.Printf("recall            %d/%d (%.0f%%)\n", caught, len(errCases), recall)
	fmt.Printf("false positives   %d/%d correct sentences (%.0f%%)\n", falsePos, len(okCases), fpRate)
	fmt.Printf("read aloud        %d/%d\n", readAloud, len(results))
}

func medianText(vals []int64) string {
	if len(vals) == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%dms", vals[len(vals)/2])
}
