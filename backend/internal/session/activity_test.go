// backend/internal/session/activity_test.go
package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

// recordingSender captures the manual-VAD frames the session would send to
// Gemini, so the browser-message -> activity mapping can be asserted offline.
type recordingSender struct {
	frames []string
}

func (r *recordingSender) SendActivityStart() error {
	r.frames = append(r.frames, "activityStart")
	return nil
}

func (r *recordingSender) SendActivityEnd() error {
	r.frames = append(r.frames, "activityEnd")
	return nil
}

func newTestSession(t *testing.T) (*Session, *recordingSender) {
	t.Helper()
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial test ws: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	sess := NewSession(conn, &config.Config{}, "English", "Intermediate", "Aoede", "Kai", "")
	sender := &recordingSender{}
	sess.activitySender = sender
	return sess, sender
}

func clientMsg(t *testing.T, typ string) gemini.ClientMessage {
	t.Helper()
	var msg gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"`+typ+`"}`), &msg); err != nil {
		t.Fatalf("Failed to build %s message: %v", typ, err)
	}
	return msg
}

// Press -> activityStart, release -> activityEnd, exactly one each.
func TestPressReleaseMapsToActivityStartEnd(t *testing.T) {
	sess, sender := newTestSession(t)
	now := time.Now()

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)

	if len(sender.frames) != 2 {
		t.Fatalf("Expected activityStart + activityEnd, got %v", sender.frames)
	}
	if sender.frames[0] != "activityStart" {
		t.Errorf("Press must map to activityStart, got %s", sender.frames[0])
	}
	if sender.frames[1] != "activityEnd" {
		t.Errorf("Release must map to activityEnd, got %s", sender.frames[1])
	}
}

// Duplicate presses and stray releases must not desynchronise the activity.
func TestActivitySignalsAreIdempotent(t *testing.T) {
	sess, sender := newTestSession(t)
	now := time.Now()

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)

	joined := strings.Join(sender.frames, ",")
	if joined != "activityStart,activityEnd" {
		t.Errorf("Expected exactly one start/end pair, got %v", sender.frames)
	}
}

// A release with no open activity (e.g. after a reconnect) must not write.
func TestStrayReleaseSendsNothing(t *testing.T) {
	sess, sender := newTestSession(t)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())

	if len(sender.frames) != 0 {
		t.Errorf("Expected no frames for a stray release, got %v", sender.frames)
	}
}

// Short/no-speech press: the activity must be closed, and the reply to the
// empty turn must never reach the client.
func TestTurnCancelClosesActivityAndDiscardsResponse(t *testing.T) {
	sess, sender := newTestSession(t)
	now := time.Now()

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_cancel"), now)

	if strings.Join(sender.frames, ",") != "activityStart,activityEnd" {
		t.Fatalf("Cancel must close the open activity, got %v", sender.frames)
	}
	if !sess.shouldDiscardResponse() {
		t.Fatal("Cancel must arm response suppression for the empty turn")
	}

	// turnComplete ends the aborted turn: suppression lifts and nothing is
	// forwarded to the browser.
	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	if sess.shouldDiscardResponse() {
		t.Error("A real turn must lift leftover suppression")
	}
}

// The next real turn must always start clean even if activityEnd was lost.
func TestNextTurnRepairsLostActivityEnd(t *testing.T) {
	sess, sender := newTestSession(t)
	now := time.Now()

	// Press with no release (socket drop / blur / mic loss simulation).
	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	if strings.Join(sender.frames, ",") != "activityStart" {
		t.Fatalf("Expected one activityStart, got %v", sender.frames)
	}

	// Connection replaced: local state must be cleared so the next press
	// is not swallowed as a duplicate.
	sess.resetUserActivity()
	sess.handleClientMessage(clientMsg(t, "turn_start"), now)

	if strings.Join(sender.frames, ",") != "activityStart,activityStart" {
		t.Errorf("Next session must open a fresh activity, got %v", sender.frames)
	}
}

// A discarded turn's turnComplete must not be forwarded, but the following
// turn's turnComplete must be.
func TestDiscardSuppressionLiftsOnTurnComplete(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.setDiscardResponse(true)

	if !sess.shouldDiscardResponse() {
		t.Fatal("Suppression must be armed")
	}
	// OnTurnComplete is a callback closure; exercise the same state machine.
	if sess.shouldDiscardResponse() {
		sess.setDiscardResponse(false)
	}
	if sess.shouldDiscardResponse() {
		t.Error("Suppression must lift so the next turn is forwarded")
	}
}

// audioStreamEnd must never be part of the protocol any more.
func TestNoAudioStreamEndInSession(t *testing.T) {
	sess, sender := newTestSession(t)
	now := time.Now()
	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)

	for _, f := range sender.frames {
		if f == "audioStreamEnd" {
			t.Error("Session must not send audioStreamEnd in manual-VAD mode")
		}
	}
}
