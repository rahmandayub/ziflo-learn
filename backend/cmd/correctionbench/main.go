// Command correctionbench measures detection quality per correction path.
//
// It sends a fixed set of utterances (20 with a known grammar error, 10
// correct) through the real correction path and reports, per utterance,
// whether a correction was produced and whether it matched the known error.
//
// The utterances are sent as TEXT (not audio) so the measurement is about
// detection quality, not speech recognition. That isolates the thing we are
// comparing between paths: whether the model sees the turn and reports on it.
//
//	go run ./cmd/correctionbench -mode blocking
//	go run ./cmd/correctionbench -mode nonblocking
//	go run ./cmd/correctionbench -mode sidecar
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/joho/godotenv"
)

// utterance is one probe: the sentence, and (for error cases) the fragment
// that must appear in the reported error span.
type utterance struct {
	text     string
	wantErr  string // "" means the sentence is correct
	category string
}

var cases = []utterance{
	// --- 20 sentences with a known error -----------------------------------
	{"Can I using a card?", "using", "verb_form"},
	{"Yesterday I go to the market.", "go", "verb_form"},
	{"She don't like coffee.", "don't", "verb_form"},
	{"I am agree with you.", "am agree", "verb_form"},
	{"He have two brothers.", "have", "verb_form"},
	{"I look forward to meet you.", "meet", "verb_form"},
	{"I arrived in the airport at 5.", "in", "preposition"},
	{"I am interested about music.", "about", "preposition"},
	{"We discussed about the plan.", "about", "preposition"},
	{"She is married with a doctor.", "with", "preposition"},
	{"I bought a umbrella yesterday.", "a umbrella", "article"},
	{"He is best student in class.", "best", "article"},
	{"I need a advice.", "a advice", "article"},
	{"There is many people here.", "is", "verb_form"},
	{"My friend live in Jakarta.", "live", "verb_form"},
	{"I did a mistake in the test.", "did", "word_choice"},
	{"I am boring in this class.", "boring", "word_form"},
	{"This is more better than that.", "more better", "word_form"},
	{"I want that you come.", "that", "word_order"},
	{"He don't has any money.", "don't has", "verb_form"},
	// --- 10 correct sentences (false-positive probes) ----------------------
	{"I went to the market yesterday.", "", ""},
	{"She likes coffee in the morning.", "", ""},
	{"We are going to travel next week.", "", ""},
	{"I have two brothers and one sister.", "", ""},
	{"He is the best student in our class.", "", ""},
	{"I arrived at the airport at five.", "", ""},
	{"I am interested in music.", "", ""},
	{"There are many people here.", "", ""},
	{"I made a mistake in the test.", "", ""},
	{"I want you to come with me.", "", ""},
}

type result struct {
	c         utterance
	reported  bool // the path produced a correction record
	matched   bool // reported AND matched the known error
	falsePos  bool // a correct sentence that was reported as an error
	missed    bool // an error sentence with no report
	latencyMS int64
	detail    string
}

func main() {
	mode := flag.String("mode", "blocking", "correction path: blocking | nonblocking | sidecar")
	timeout := flag.Duration("timeout", 25*time.Second, "per-utterance timeout")
	flag.Parse()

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

	client, err := dialLive(apiKey, model, *mode)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer client.conn.Close()

	results := make([]result, 0, len(cases))
	for i, c := range cases {
		// A probe can kill the socket (timeout, provider reset). Reconnect so
		// one failure cannot invalidate every later measurement.
		if client == nil || client.conn == nil {
			client, err = dialLive(apiKey, model, *mode)
			if err != nil {
				log.Printf("reconnect failed at item %d: %v", i+1, err)
				results = append(results, result{c: c, missed: c.wantErr != "", detail: "reconnect failed"})
				continue
			}
		}
		r := probe(client, c, i+1, *timeout)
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
		fmt.Printf("%2d %-38s %-10s %s\n", i+1, truncate(c.text, 38), mark, r.detail)
		time.Sleep(400 * time.Millisecond)
	}

	summarise(*mode, results)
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

func dialLive(apiKey, model, mode string) (*liveClient, error) {
	endpoint := fmt.Sprintf(
		"wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key=%s",
		apiKey,
	)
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
	if mode == "nonblocking" {
		tool["behavior"] = "NON_BLOCKING"
	}
	setup := map[string]any{"setup": map[string]any{
		"model":            model,
		"tools":            []any{map[string]any{"functionDeclarations": []any{tool}}},
		"generationConfig": map[string]any{"responseModalities": []string{"AUDIO"}},
		"systemInstruction": map[string]any{"parts": []any{map[string]any{
			"text": "You are Kai, a warm English tutor. For EVERY learner turn, call report_learning_feedback with the learner's exact words, whether or not there is an error. Keep spoken replies to one short sentence and never speak the correction aloud.",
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

// probe sends one utterance as text and collects the tool call for it.
func probe(c *liveClient, u utterance, n int, timeout time.Duration) result {
	res := result{c: u}
	start := time.Now()

	// One text turn, then end it.
	// Text turns are not wrapped in activityStart/activityEnd: with automatic
	// VAD disabled, a text realtimeInput is its own turn. Wrapping it produced
	// "1007 invalid payload / Precondition check failed".
	_ = c.conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": u.text}})

	deadline := time.After(timeout)
	for {
		select {
		case <-deadline:
			res.latencyMS = time.Since(start).Milliseconds()
			res.missed = u.wantErr != ""
			if !res.missed {
				res.detail = "no report"
			}
			return res
		default:
		}

		c.conn.SetReadDeadline(time.Now().Add(timeout))
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			res.latencyMS = time.Since(start).Milliseconds()
			res.missed = u.wantErr != ""
			res.detail = "read: " + err.Error()
			return res
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) != nil {
			continue
		}

		if tc, ok := f["toolCall"].(map[string]any); ok {
			if r, ok := takeToolCall(c, tc, u); ok {
				r.latencyMS = time.Since(start).Milliseconds()
				waitTurnComplete(c, 8*time.Second)
				return r
			}
		}

		if sc, ok := f["serverContent"].(map[string]any); ok {
			if done, _ := sc["turnComplete"].(bool); done {
				// A tool call for this turn can arrive AFTER turnComplete
				// (async path), so give it a grace window. Returning here
				// immediately would leave the call queued and attribute it to
				// the NEXT probe, shifting every result by one.
				grace := time.Now().Add(2500 * time.Millisecond)
				for time.Now().Before(grace) {
					c.conn.SetReadDeadline(grace)
					_, m2, e2 := c.conn.ReadMessage()
					if e2 != nil {
						break
					}
					var f2 map[string]any
					if json.Unmarshal(m2, &f2) != nil {
						continue
					}
					if tc2, ok2 := f2["toolCall"].(map[string]any); ok2 {
						if r2, ok3 := takeToolCall(c, tc2, u); ok3 {
							r2.latencyMS = time.Since(start).Milliseconds()
							return r2
						}
					}
				}
				res.latencyMS = time.Since(start).Milliseconds()
				res.missed = u.wantErr != ""
				res.detail = "turn ended, no report"
				return res
			}
		}
	}
}

// takeToolCall acknowledges a tool call and records it as this probe's result.
func takeToolCall(c *liveClient, tc map[string]any, u utterance) (result, bool) {
	calls, _ := tc["functionCalls"].([]any)
	for _, raw := range calls {
		fc, _ := raw.(map[string]any)
		if fc == nil || fc["name"] != "report_learning_feedback" {
			continue
		}
		_ = c.conn.WriteJSON(map[string]any{"toolResponse": map[string]any{
			"functionResponses": []any{map[string]any{
				"id": fc["id"], "name": fc["name"], "response": map[string]any{"status": "ok"},
			}},
		}})
		args, _ := fc["args"].(map[string]any)
		r := result{c: u, reported: true}
		r.detail = describe(args)
		if os.Getenv("BENCH_DEBUG") != "" {
			raw, _ := json.Marshal(args)
			r.detail = string(raw)
			if len(r.detail) > 220 {
				r.detail = r.detail[:220]
			}
		}
		r.matched, r.falsePos = classify(args, u)
		return r, true
	}
	return result{}, false
}

func describe(args map[string]any) string {
	status, _ := args["status"].(string)
	errs, _ := args["errors"].([]any)
	parts := make([]string, 0, len(errs))
	for _, e := range errs {
		m, _ := e.(map[string]any)
		if m == nil {
			continue
		}
		o := spanText(m, "original", "span_original")
		cor := spanText(m, "corrected", "span_corrected")
		parts = append(parts, strings.TrimSpace(o)+"->"+strings.TrimSpace(cor))
	}
	if len(parts) == 0 {
		return status
	}
	return status + ": " + strings.Join(parts, ", ")
}

// classify decides whether a report is a true positive, a miss, or a false
// positive, using the known error fragment for that utterance.
func classify(args map[string]any, u utterance) (matched, falsePos bool) {
	status, _ := args["status"].(string)
	errs, _ := args["errors"].([]any)

	reportedError := false
	spanHit := false
	for _, e := range errs {
		m, _ := e.(map[string]any)
		if m == nil {
			continue
		}
		o := spanText(m, "original", "span_original")
		cor := spanText(m, "corrected", "span_corrected")
		if strings.TrimSpace(o) == "" || strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(cor)) {
			continue
		}
		reportedError = true
		if u.wantErr != "" && containsFrag(o, u.wantErr) {
			spanHit = true
		}
	}
	if u.wantErr == "" {
		// A correct sentence: any reported error is a false positive.
		return false, reportedError || status == "corrected"
	}
	return spanHit, false
}

// spanText reads a span field, accepting the canonical key and the legacy
// alias, exactly like the production parser.
func spanText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// containsFrag reports whether the reported span and the known error overlap
// in either direction. The model may legitimately narrow a phrase to the exact
// word that changes ("a umbrella" reported as "a" -> "an"), so requiring the
// span to contain the whole phrase would under-count real detections.
func containsFrag(haystack, needle string) bool {
	h := strings.ToLower(strings.ReplaceAll(haystack, "’", "'"))
	n := strings.ToLower(strings.ReplaceAll(needle, "’", "'"))
	if strings.Contains(h, n) || strings.Contains(n, h) {
		return true
	}
	// Fall back to word overlap: any content word in common.
	words := strings.Fields(n)
	for _, w := range words {
		if len(w) > 2 && strings.Contains(h, w) {
			return true
		}
	}
	return false
}

// waitTurnComplete reads until turnComplete (or the timeout), acknowledging any
// further tool calls so the session keeps flowing.
func waitTurnComplete(c *liveClient, max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		c.conn.SetReadDeadline(deadline)
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		if tc, ok := f["toolCall"].(map[string]any); ok {
			calls, _ := tc["functionCalls"].([]any)
			resps := make([]any, 0, len(calls))
			for _, raw := range calls {
				fc, _ := raw.(map[string]any)
				if fc != nil {
					resps = append(resps, map[string]any{"id": fc["id"], "name": fc["name"],
						"response": map[string]any{"status": "ok"}})
				}
			}
			if len(resps) > 0 {
				_ = c.conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resps}})
			}
		}
		if sc, ok := f["serverContent"].(map[string]any); ok {
			if done, _ := sc["turnComplete"].(bool); done {
				return
			}
		}
	}
}

// drainTurn reads until the reply completes, so probes do not overlap.
func drainTurn(c *liveClient, max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		c.conn.SetReadDeadline(deadline)
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		if tc, ok := f["toolCall"].(map[string]any); ok {
			calls, _ := tc["functionCalls"].([]any)
			resps := make([]any, 0, len(calls))
			for _, raw := range calls {
				fc, _ := raw.(map[string]any)
				if fc != nil {
					resps = append(resps, map[string]any{"id": fc["id"], "name": fc["name"],
						"response": map[string]any{"status": "ok"}})
				}
			}
			if len(resps) > 0 {
				_ = c.conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resps}})
			}
		}
		if sc, ok := f["serverContent"].(map[string]any); ok {
			if done, _ := sc["turnComplete"].(bool); done {
				return
			}
		}
	}
}

func summarise(mode string, results []result) {
	var errCases, okCases []result
	for _, r := range results {
		if r.c.wantErr == "" {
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
	lat := make([]int64, 0, len(results))
	for _, r := range results {
		if r.latencyMS > 0 {
			lat = append(lat, r.latencyMS)
		}
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })

	recall := 0.0
	if len(errCases) > 0 {
		recall = 100 * float64(caught) / float64(len(errCases))
	}
	fpRate := 0.0
	if len(okCases) > 0 {
		fpRate = 100 * float64(falsePos) / float64(len(okCases))
	}

	fmt.Printf("\n=== %s ===\n", mode)
	fmt.Printf("recall            %d/%d (%.0f%%)\n", caught, len(errCases), recall)
	fmt.Printf("false positives   %d/%d correct sentences (%.0f%%)\n", falsePos, len(okCases), fpRate)
	if len(lat) > 0 {
		fmt.Printf("report latency    median %dms, p95 %dms\n", lat[len(lat)/2], lat[len(lat)*95/100])
	}
}
