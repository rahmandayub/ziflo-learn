// backend/internal/session/session_id_test.go
package session

import (
	"regexp"
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
)

// ulidShape is the Crockford base32 form used by ULID: 26 chars, no I/L/O/U.
var ulidShape = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// A session must carry a correlation id from the moment it exists: without one,
// a client log line and a server log line cannot be joined (TRC-2).
func TestNewSessionMintsSessionID(t *testing.T) {
	sess, _ := newTestSession(t)

	if sess.sessionID == "" {
		t.Fatal("NewSession must mint a session id")
	}
	if !ulidShape.MatchString(sess.sessionID) {
		t.Errorf("session id must be a 26-char ULID, got %q", sess.sessionID)
	}
}

// Two calls must never share an id, or correlation silently merges sessions.
func TestSessionIDsAreUnique(t *testing.T) {
	a, _ := newTestSession(t)
	b, _ := newTestSession(t)

	if a.sessionID == b.sessionID {
		t.Errorf("two sessions shared the id %q", a.sessionID)
	}
}

// Ids must sort in creation order so logs can be ranged by time without a
// timestamp join (ULID timestamp prefix).
func TestSessionIDsSortInCreationOrder(t *testing.T) {
	a, _ := newTestSession(t)
	time.Sleep(2 * time.Millisecond)
	b, _ := newTestSession(t)

	if a.sessionID >= b.sessionID {
		t.Errorf("session ids must be monotonic, got %q then %q", a.sessionID, b.sessionID)
	}
}

// The first status frame is how the browser learns the id (TRC-2).
func TestStatusFrameCarriesSessionID(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.sendStatus("connecting", "Connecting...")

	select {
	case msg := <-received:
		if msg.SessionID != sess.sessionID {
			t.Errorf("expected session id %q on the status frame, got %q", sess.sessionID, msg.SessionID)
		}
		if msg.Status != "connecting" {
			t.Errorf("expected status to survive, got %q", msg.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the status frame")
	}
}

// Audio frames are high-frequency; they must not grow by 30 bytes each.
func TestAudioFramesDoNotCarrySessionID(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.sendClientMessage(gemini.ServerMessage{Type: "audio", Data: "AAAA"})

	select {
	case msg := <-received:
		if msg.SessionID != "" {
			t.Errorf("audio frames must stay lean, got session id %q", msg.SessionID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the audio frame")
	}
}
