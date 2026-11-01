// backend/internal/session/log_once_test.go
package session

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ziflo/backend/internal/obs"
)

// countLevel returns how many records at the given level a sink produced.
func countLevel(t *testing.T, out, level string) int {
	t.Helper()
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec["level"] == level {
			n++
		}
	}
	return n
}

// One failure must produce exactly one error record (ERR-4). Logging at every
// hop inflates alert counts: a single provider error would page three times.
func TestApiErrorLoggedExactlyOnce(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newSessionWithClient(t)
	sess.log = obs.NewLoggerWithWriter(&buf, false)

	// Drive the same path readLoop takes for a provider error frame.
	sess.handleApiError(assertErr("gemini error (429): quota"))

	out := buf.String()
	if got := countLevel(t, out, "ERROR"); got != 1 {
		t.Errorf("expected exactly 1 error record, got %d:\n%s", got, out)
	}
}

// A transport read error is delegated to the session for the reconnect
// decision; it must not also be logged at error by the client.
func TestTransportErrorIsLoggedOnce(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newSessionWithClient(t)
	sess.log = obs.NewLoggerWithWriter(&buf, false)

	sess.handleTransportError(assertErr("connection reset by peer"))

	out := buf.String()
	// With no resume handle the session escalates to a user-visible error:
	// exactly one error record, no matter how many layers saw it.
	if got := countLevel(t, out, "ERROR"); got != 1 {
		t.Errorf("expected exactly 1 error record, got %d:\n%s", got, out)
	}
}

type assertErr string

func (e assertErr) Error() string { return string(e) }
