// backend/internal/session/error_contract_test.go
package session

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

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

// A provider error must never cross the wire verbatim: the client gets a stable
// code and a user-safe sentence, while the detail stays in the server log.
func TestProviderErrorIsNotForwardedVerbatim(t *testing.T) {
	sess, received := newSessionWithClient(t)

	upstream := errors.New(`gemini error (500): internal key=AIzaSECRET project=ziflo-prod`)
	sess.sendClientError("upstream_unavailable", "Kai could not reach the tutor service. Please retry.", upstream)

	select {
	case msg := <-received:
		if msg.Type != "error" {
			t.Fatalf("expected an error frame, got %q", msg.Type)
		}
		if msg.Code != "upstream_unavailable" {
			t.Errorf("expected a stable machine code, got %q", msg.Code)
		}
		if strings.Contains(msg.Message, "AIzaSECRET") {
			t.Errorf("provider detail leaked to the browser: %q", msg.Message)
		}
		if strings.Contains(msg.Message, "gemini error") {
			t.Errorf("raw provider error leaked to the browser: %q", msg.Message)
		}
		if msg.Message == "" {
			t.Error("a user-safe message is required")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
	}
}

// The error frame must carry the session id so a support ticket can be joined
// to server logs (TRC-2).
func TestErrorFrameCarriesSessionID(t *testing.T) {
	sess, received := newSessionWithClient(t)
	sess.sessionID = "01JABCDEF"

	sess.sendClientError("upstream_unavailable", "Please retry.", errors.New("boom"))

	select {
	case msg := <-received:
		if msg.SessionID != "01JABCDEF" {
			t.Errorf("expected session id on the error frame, got %q", msg.SessionID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
	}
}

// The server log must not become the leak the browser was spared: provider
// errors can embed the API key or request metadata (ERR-8).
func TestServerLogRedactsSecretsFromErrors(t *testing.T) {
	sess, _ := newSessionWithClient(t)

	upstream := errors.New(`dial failed: wss://host/ws?key=AIzaSECRET123&x=1`)
	out := captureSessionLog(t, sess, func() {
		sess.sendClientError("upstream_unavailable", "Please retry.", upstream)
	})

	if strings.Contains(out, "AIzaSECRET123") {
		t.Errorf("API key leaked into the server log: %s", out)
	}
	if !strings.Contains(out, "upstream_unavailable") {
		t.Errorf("expected the classification to survive redaction, got: %s", out)
	}
}

// A nil error must still produce a safe frame (defensive: callers pass the
// classification, not necessarily a Go error).
func TestSendClientErrorToleratesNilError(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.sendClientError("internal", "Something went wrong.", nil)

	select {
	case msg := <-received:
		if msg.Code != "internal" || msg.Message != "Something went wrong." {
			t.Errorf("unexpected frame: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
	}
}

// A 429 is a slow-down, not a failure: the client gets a distinct code with
// wait-and-continue copy instead of the fatal restart message.
func TestRateLimitErrorIsNotFatal(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.handleApiError(&gemini.ApiError{Code: 429, Status: "RESOURCE_EXHAUSTED", Msg: "quota"})

	select {
	case msg := <-received:
		if msg.Type != "error" {
			t.Fatalf("expected an error frame, got %q", msg.Type)
		}
		if msg.Code != "upstream_rate_limited" {
			t.Errorf("429 must map to upstream_rate_limited, got %q", msg.Code)
		}
		if strings.Contains(msg.Message, "restart") {
			t.Errorf("rate-limit copy must not demand a restart: %q", msg.Message)
		}
		if msg.Message == "" {
			t.Error("user-safe copy is required")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
	}
}

// A non-429 provider error keeps the fatal contract.
func TestNonRateLimitErrorStaysFatal(t *testing.T) {
	sess, received := newSessionWithClient(t)

	sess.handleApiError(&gemini.ApiError{Code: 500, Status: "INTERNAL", Msg: "boom"})

	select {
	case msg := <-received:
		if msg.Code != "upstream_error" {
			t.Errorf("non-429 must stay upstream_error, got %q", msg.Code)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
	}
}
