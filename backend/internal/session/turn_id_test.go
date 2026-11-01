// backend/internal/session/turn_id_test.go
package session

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

// turnMsg builds a client frame with an optional turn_id.
func turnMsg(t *testing.T, typ string, turnID int) gemini.ClientMessage {
	t.Helper()
	raw := `{"type":"` + typ + `"}`
	if turnID > 0 {
		raw = `{"type":"` + typ + `","turn_id":` + itoa(turnID) + `}`
	}
	var msg gemini.ClientMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		t.Fatalf("Failed to build %s message: %v", typ, err)
	}
	return msg
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// newTurnDebugSession enables diagnostics so turn-id provenance is observable.
func newTurnDebugSession(t *testing.T) (*Session, *recordingSender) {
	t.Helper()
	sess, sender := newTestSession(t)
	sess.cfg = &config.Config{Debug: true}
	return sess, sender
}

// The client owns the turn id (TRC-3): the backend must adopt it verbatim so
// both sides log the same number.
func TestBackendAdoptsClientTurnID(t *testing.T) {
	sess, _ := newTestSession(t)
	now := time.Now()

	sess.handleClientMessage(turnMsg(t, "turn_start", 42), now)

	if got := sess.currentTurnID(); got != 42 {
		t.Errorf("backend must adopt the client turn id, got %d want 42", got)
	}
}

// A client that does not send turn_id must still work: the backend allocates
// one and records that it did (TRC-5, backward compatibility).
func TestBackendFallsBackWhenTurnIDMissing(t *testing.T) {
	sess, _ := newTurnDebugSession(t)

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(clientMsg(t, "turn_start"), time.Now())
	})

	if got := sess.currentTurnID(); got != 1 {
		t.Errorf("expected a server-allocated id of 1, got %d", got)
	}
	if !strings.Contains(out, "turn_id_source=server_fallback") {
		t.Errorf("fallback must be visible in the log, got: %s", out)
	}
}

// When the client supplies the id, the log must say so, so a divergence is
// attributable to one side.
func TestBackendLogsClientTurnIDSource(t *testing.T) {
	sess, _ := newTurnDebugSession(t)

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(turnMsg(t, "turn_start", 7), time.Now())
	})

	if !strings.Contains(out, "turn_id_source=client") {
		t.Errorf("expected turn_id_source=client, got: %s", out)
	}
	if !strings.Contains(out, "turn=7") {
		t.Errorf("expected the adopted id in the log, got: %s", out)
	}
}

// The reply frame must carry the same id so the browser can pair its turn with
// the server's answer.
func TestTurnCompleteFrameEchoesTurnID(t *testing.T) {
	sess, received := newSessionWithClient(t)

	// Drive the callback the same way readLoop does.
	sess.handleClientMessage(turnMsg(t, "turn_start", 11), time.Now())
	sess.handleTurnComplete()

	select {
	case msg := <-received:
		if msg.Type != "turn_complete" {
			t.Fatalf("expected turn_complete, got %q", msg.Type)
		}
		if msg.TurnID != 11 {
			t.Errorf("turn_complete must echo the turn id, got %d", msg.TurnID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the turn_complete frame")
	}
}

// A late client id that goes backwards (client reloaded mid-session) must be
// adopted but flagged: silently accepting it would hide the divergence.
func TestBackwardTurnIDIsAdoptedAndFlagged(t *testing.T) {
	sess, _ := newTurnDebugSession(t)

	sess.handleClientMessage(turnMsg(t, "turn_start", 20), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 20), time.Now())

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(turnMsg(t, "turn_start", 3), time.Now())
	})

	if got := sess.currentTurnID(); got != 3 {
		t.Errorf("client id is authoritative, got %d", got)
	}
	if !strings.Contains(out, "turn_id_divergence") {
		t.Errorf("a backward id must be flagged, got: %s", out)
	}
}
