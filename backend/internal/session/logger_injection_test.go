// backend/internal/session/logger_injection_test.go
package session

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
)

// geminiTextMsg builds a typed-input frame carrying learner text.
func geminiTextMsg(text string) gemini.ClientMessage {
	return gemini.ClientMessage{
		Type: "text_chunk",
		Data: map[string]interface{}{"text": text},
	}
}

// A session must emit through the injected logger, not the global one, so the
// sink policy applies and tests can assert on records (DEC-4, LOG-17).
func TestSessionEmitsThroughInjectedLogger(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newTestSession(t)
	sess.cfg = &config.Config{Debug: true}
	sess.log = obs.NewLoggerWithWriter(&buf, true).WithSession(sess.sessionID)

	sess.handleClientMessage(turnMsg(t, "turn_start", 5), time.Now())

	out := buf.String()
	if out == "" {
		t.Fatal("expected the session to emit through the injected logger")
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("injected sink must produce JSON, got %q", line)
		}
	}
	if !strings.Contains(out, sess.sessionID) {
		t.Errorf("records must carry the session id, got: %s", out)
	}
}

// The injected logger must never receive learner content, even at debug level:
// the sink redacts, but the session must not rely on that alone.
func TestSessionDoesNotPassPayloadsToLogger(t *testing.T) {
	var buf bytes.Buffer
	sess, received := newSessionWithClient(t)
	sess.cfg = &config.Config{Debug: true, MaxTextLen: 500}
	sess.log = obs.NewLoggerWithWriter(&buf, true)

	// Typed input carries learner text.
	sess.handleClientMessage(geminiTextMsg("secret utterance"), time.Now())

	out := buf.String()
	if strings.Contains(out, "secret utterance") {
		t.Errorf("learner text reached the logger: %s", out)
	}
	_ = received
}

// Debug lines stay silent when the flag is off, even through the new sink.
func TestSessionDebugStaysQuietWhenDisabled(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newTestSession(t)
	sess.cfg = &config.Config{Debug: false}
	sess.log = obs.NewLoggerWithWriter(&buf, false)

	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())

	if strings.Contains(buf.String(), "turn.activity") {
		t.Errorf("debug output must be gated, got: %s", buf.String())
	}
}
