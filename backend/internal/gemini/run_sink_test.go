//go:build liveeval

package gemini

// Shared sink for live-eval tests that used to be log-only.
//
// A run that prints numbers is not reproducible: the numbers vanish with the
// terminal. Each of these tests now writes the same two artifacts as the main
// harness (results.jsonl + summary.md with a commit line), so eval_report.py
// can score the run and a later reader can tell which code produced it.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// liveRunSink resolves ZIFLO_EVAL_OUT (or fallback), creates it, and returns
// the directory plus a summary builder already carrying the provenance line.
func liveRunSink(t *testing.T, fallback, title string, corpusPaths ...string) (string, *strings.Builder) {
	t.Helper()
	dir := os.Getenv("ZIFLO_EVAL_OUT")
	if dir == "" {
		dir = fallback
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create sink dir: %v", err)
	}

	corpus := ""
	for _, cp := range corpusPaths {
		if cp != "" {
			corpus += fmt.Sprintf(" · corpus %s sha=%s", filepath.Base(cp), fileSHA12(cp))
		}
	}
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	b.WriteString(fmt.Sprintf("Run: %s · model: %s · commit: %s%s\n\n",
		time.Now().Format(time.RFC3339), CanonicalModel, gitHeadShort(), corpus))
	return dir, &b
}

// writeLiveRows writes one JSON object per row. Row shape is intentionally the
// subset eval_report.py understands, plus a raw payload for rescoring.
func writeLiveRows(t *testing.T, dir string, rows []map[string]any) {
	t.Helper()
	var raw strings.Builder
	for _, r := range rows {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal sink row: %v", err)
		}
		raw.Write(b)
		raw.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "results.jsonl"), []byte(raw.String()), 0o644); err != nil {
		t.Fatalf("write results: %v", err)
	}
}

// writeLiveSummary appends the accumulated summary text to summary.md.
func writeLiveSummary(t *testing.T, dir string, summary *strings.Builder) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "summary.md"), []byte(summary.String()), 0o644); err != nil {
		t.Fatalf("write summary: %v", err)
	}
}
