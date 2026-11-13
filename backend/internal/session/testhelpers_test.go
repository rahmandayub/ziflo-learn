package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

// newSessionWithClient returns a Session wired to a real (in-process) browser
// socket and a channel of frames the "browser" received.
func newSessionWithClient(t *testing.T) (*Session, <-chan gemini.ServerMessage) {
	t.Helper()
	upgrader := websocket.Upgrader{}
	received := make(chan gemini.ServerMessage, 8)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			_, msgBytes, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var sm gemini.ServerMessage
			if err := json.Unmarshal(msgBytes, &sm); err == nil {
				received <- sm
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

	return NewSession(conn, &config.Config{}, "English", "Intermediate", "Aoede", "Kai", ""), received
}
