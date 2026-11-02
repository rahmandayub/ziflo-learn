// backend/internal/obs/log_test.go
package obs

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// decode splits the sink output into records and fails if any line is not a
// standalone JSON object (LOG-1: one object per line).
func decode(t *testing.T, out string) []map[string]any {
	t.Helper()
	var recs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q (%v)", line, err)
		}
		recs = append(recs, rec)
	}
	return recs
}

// Redaction is enforced at the sink, not only at call sites (LOG-11). A caller
// that passes a denied key must not be able to leak it.
func TestSinkRedactsDeniedKeys(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, true)

	log.Info("learning.feedback",
		"text", "yesterday I go to market",
		"original", "go",
		"corrected", "went",
		"status", "corrected",
	)

	out := buf.String()
	for _, secret := range []string{"yesterday I go to market", `"go"`, `"went"`} {
		if strings.Contains(out, secret) {
			t.Errorf("denied value leaked: %q in %s", secret, out)
		}
	}
	// The safe field must survive so the record is still useful.
	rec := decode(t, out)[0]
	if rec["status"] != "corrected" {
		t.Errorf("safe field lost: %v", rec)
	}
}

// Denied keys are matched case-insensitively and on the terminal segment.
func TestSinkRedactsCompoundAndMixedCaseKeys(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, true)

	log.Info("x", "Transcript", "hello", "API_KEY", "sk-123", "audioBytes", "AAAA")

	out := buf.String()
	for _, secret := range []string{"hello", "sk-123", "AAAA"} {
		if strings.Contains(out, secret) {
			t.Errorf("denied value leaked: %q in %s", secret, out)
		}
	}
}

// Free-form strings are bounded so one bad value cannot flood a log store.
func TestSinkTruncatesLongStrings(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, true)

	log.Info("x", "reason", strings.Repeat("a", 500))

	rec := decode(t, buf.String())[0]
	got, _ := rec["reason"].(string)
	if len(got) > 200 {
		t.Errorf("value not truncated: %d chars", len(got))
	}
	if rec["truncated"] != true {
		t.Errorf("truncation must be flagged, got %v", rec["truncated"])
	}
}

// Verbose output is opt-in (LOG-13).
func TestDebugLevelGatedWhenDisabled(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, false)

	log.Debug("turn.frame", "n", 1)

	if strings.Contains(buf.String(), "turn.frame") {
		t.Errorf("debug must be dropped when disabled, got: %s", buf.String())
	}
}

func TestDebugLevelEmittedWhenEnabled(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, true)

	log.Debug("turn.frame", "n", 1)

	if !strings.Contains(buf.String(), "turn.frame") {
		t.Errorf("debug must be emitted when enabled, got: %s", buf.String())
	}
}

// Every record carries the service constant so a shared log store can tell
// processes apart (LOG-2).
func TestRecordsCarryService(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, false)

	log.Info("session.opened")

	rec := decode(t, buf.String())[0]
	if rec["service"] != "ziflo-backend" {
		t.Errorf("expected service=ziflo-backend, got %v", rec["service"])
	}
	if rec["level"] != "INFO" {
		t.Errorf("expected a level field, got %v", rec["level"])
	}
}

// A logger derived for a session carries the correlation id on every record
// (TRC-2/TRC-4).
func TestWithSessionAttachesCorrelation(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, false).WithSession("01JABC")

	log.Info("turn.activity_start", "turn_id", 3)

	rec := decode(t, buf.String())[0]
	if rec["session_id"] != "01JABC" {
		t.Errorf("expected session_id on the record, got %v", rec["session_id"])
	}
	if rec["turn_id"] != float64(3) {
		t.Errorf("expected turn_id on the record, got %v", rec["turn_id"])
	}
}

// Free-form values are scrubbed for embedded credentials: error text and
// provider prose have no key to match but can still carry `key=...` material
// (a transport error echoing the request URL prints the API key otherwise).
func TestSinkScrubsCredentialsInFreeFormValues(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, true)

	log.Error("session.error",
		"code", "upstream_error",
		"err", "dial wss://host/ws?key=AIzaSECRET&x=1: timeout",
		"note", "token=tokSECRET expired",
	)

	out := buf.String()
	for _, secret := range []string{"AIzaSECRET", "tokSECRET"} {
		if strings.Contains(out, secret) {
			t.Errorf("credential leaked: %q in %s", secret, out)
		}
	}
	if !strings.Contains(out, "key=[REDACTED]") || !strings.Contains(out, "token=[REDACTED]") {
		t.Errorf("redaction markers missing: %s", out)
	}
}

// The pattern covers the credential spellings the codebase can emit.
func TestRedactSecretsPatterns(t *testing.T) {
	cases := map[string]string{
		"key=ABC123":               "key=[REDACTED]",
		"api_key=ABC123":           "api_key=[REDACTED]",
		"token=ABC123":             "token=[REDACTED]",
		"authorization=Bearer ABC": "authorization=[REDACTED] ABC",
		"KEY=ABC123":               "KEY=[REDACTED]",
		`url "?key=ABC123" failed`: `url "?key=[REDACTED]" failed`,
		"no credentials here":      "no credentials here",
		"monkey business":          "monkey business",
	}
	for in, want := range cases {
		if got := RedactSecrets(in); got != want {
			t.Errorf("RedactSecrets(%q) = %q, want %q", in, got, want)
		}
	}
}

// A bare Gemini key (no `key=` prefix) must never survive the sink. This is
// the shape a panic value or provider echo carries when there is no key to
// match. Uses a long fake key so the test cannot be mistaken for a real one.
func TestSinkNeverEmitsKeyShapedValues(t *testing.T) {
	var buf bytes.Buffer
	log := NewLoggerWithWriter(&buf, true)
	fakeKey := "AIza" + strings.Repeat("F", 31)

	log.Error("session.error", "code", "upstream_error", "err", "dial failed with "+fakeKey+" in prose")
	log.Info("x", "note", "saw "+fakeKey+" bare")

	out := buf.String()
	if strings.Contains(out, fakeKey) {
		t.Errorf("key-shaped value leaked into log output: %s", out)
	}
	if !strings.Contains(out, "[REDACTED_API_KEY]") {
		t.Errorf("bare key must be replaced with [REDACTED_API_KEY], got: %s", out)
	}
}
