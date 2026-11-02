// Package benchkit shares the audio-benchmark corpus and the detection
// verdicts between the session-path matrix bench (cmd/latencybench) and the
// direct-dial detection probe (cmd/correctionbench), so both tools classify
// identically.
package benchkit

import (
	"encoding/json"
	"os"
	"strings"
)

// Entry is one probe: the fixture file, the sentence it speaks, and (for
// error cases) the fragment the reported error span must overlap.
type Entry struct {
	File     string `json:"file"`
	Text     string `json:"text"`
	WantErr  string `json:"want_err"`
	Category string `json:"category"`
}

// LoadManifest reads the fixture manifest (file, text, want_err, category).
// The manifest is the single source of truth: generate.sh synthesises the
// PCM files from these same texts.
func LoadManifest(path string) ([]Entry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// Verdict classifies one correction report against the known error. It
// accepts the decoded tool-call args (or a learning_feedback frame payload)
// so both benches share the rule.
func Verdict(args map[string]any, wantErr string) (reported, matched, falsePos bool) {
	status, _ := args["status"].(string)
	errs, _ := args["errors"].([]any)

	reportedError := false
	spanHit := false
	for _, e := range errs {
		m, _ := e.(map[string]any)
		if m == nil {
			continue
		}
		o := SpanText(m, "original", "span_original")
		cor := SpanText(m, "corrected", "span_corrected")
		if strings.TrimSpace(o) == "" || strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(cor)) {
			continue
		}
		reportedError = true
		if wantErr != "" && ContainsFrag(o, cor, wantErr) {
			spanHit = true
		}
	}
	reported = reportedError || status == "corrected"
	if wantErr == "" {
		// A correct sentence: any reported error is a false positive.
		return reported, false, reported
	}
	return reported, spanHit, false
}

// Describe renders a one-line console summary of a correction report: the
// status plus the changed spans. Console-only detail for the operator; it is
// never logged to the persistent log.
func Describe(args map[string]any) string {
	if args == nil {
		return "no report"
	}
	status, _ := args["status"].(string)
	errs, _ := args["errors"].([]any)
	parts := make([]string, 0, len(errs))
	for _, e := range errs {
		m, _ := e.(map[string]any)
		if m == nil {
			continue
		}
		o := SpanText(m, "original", "span_original")
		cor := SpanText(m, "corrected", "span_corrected")
		parts = append(parts, strings.TrimSpace(o)+"->"+strings.TrimSpace(cor))
	}
	if len(parts) == 0 {
		if status == "" {
			return "no report"
		}
		return status
	}
	return status + ": " + strings.Join(parts, ", ")
}

// SpanText reads a span field, accepting the canonical key and the legacy
// alias, exactly like the production parser.
func SpanText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ContainsFrag reports whether the reported span and the known error overlap
// in either direction. The model may legitimately narrow a phrase to the
// exact word that changes ("a umbrella" reported as "a" -> "an"), so
// requiring the span to contain the whole phrase would under-count real
// detections.
func ContainsFrag(haystack, corrected, needle string) bool {
	h := norm(haystack)
	n := norm(needle)
	if strings.Contains(h, n) || strings.Contains(n, h) {
		return true
	}
	// Fall back to word overlap: any content word in common, on either side
	// of the correction.
	for _, w := range strings.Fields(n) {
		if len(w) > 2 && strings.Contains(h, w) {
			return true
		}
	}
	for _, w := range strings.Fields(norm(corrected)) {
		if len(w) > 2 && strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// ReadAloud reports whether Kai's spoken reply (transcript) reads the
// correction aloud: it recites the corrected sentence, or echoes a run of 4+
// consecutive corrected words that includes one of the CHANGED words (a word
// in the correction absent from the learner's utterance). The changed-word
// requirement is what separates recitation from natural conversational echo:
// "the market sounds fun" shares topic words but no correction, while "you
// should say yesterday I went" carries the fix. Single-word overlap never
// counts. When every changed word is tiny ("is"->"are"), any 4-word run of
// the correction still counts, since there is no bigger evidence to demand.
func ReadAloud(kaiText, original, correctedFull string) bool {
	kai := normWords(kaiText)
	if len(kai) == 0 {
		return false
	}
	corr := normWords(correctedFull)
	if len(corr) == 0 {
		return false
	}
	orig := map[string]bool{}
	for _, w := range normWords(original) {
		orig[w] = true
	}
	changed := map[string]bool{}
	for _, w := range corr {
		if !orig[w] && len(w) > 2 {
			changed[w] = true
		}
	}
	joined := " " + strings.Join(kai, " ") + " "
	if len(corr) >= 2 && strings.Contains(joined, " "+strings.Join(corr, " ")+" ") {
		return true
	}
	for i := 0; i+4 <= len(corr); i++ {
		run := corr[i : i+4]
		if !strings.Contains(joined, " "+strings.Join(run, " ")+" ") {
			continue
		}
		if len(changed) == 0 {
			return true
		}
		for _, w := range run {
			if changed[w] {
				return true
			}
		}
	}
	return false
}

func norm(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	return strings.TrimSpace(s)
}

// normWords lowercases, strips punctuation and splits into words.
func normWords(s string) []string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	cleaned := make([]rune, 0, len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '\'' || r == ' ' {
			cleaned = append(cleaned, r)
		} else {
			cleaned = append(cleaned, ' ')
		}
	}
	return strings.Fields(string(cleaned))
}
