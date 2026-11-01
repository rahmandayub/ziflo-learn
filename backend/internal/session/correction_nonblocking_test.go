// backend/internal/session/correction_nonblocking_test.go
package session

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

// A browser socket that has stopped reading is the condition that used to
// stall the Gemini read loop. A real peer may still accept a lot of data, so
// the stall is enforced by a conn-level write deadline: writes past it fail
// after blocking for the full deadline, which is what "the browser is not
// draining" looks like from the server.
type stallingClient struct {
	conn     *websocket.Conn
	deadline time.Duration
}

func newStallingClientSession(t *testing.T) *Session {
	t.Helper()
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		// Never read: the peer stops draining.
		<-r.Context().Done()
		_ = conn
	}))
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial test ws: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return NewSession(conn, &config.Config{}, "English", "Intermediate", "Aoede", "Kai", "")
}

// The Gemini read loop must not wait for the browser to accept a correction.
//
// The assertion is about what the caller observes: dispatchLearningFeedback
// returns promptly. The stalling sink below takes far longer than that budget
// to accept a write, so a blocking implementation cannot pass.
func TestLearningFeedbackDoesNotBlockTheReadLoop(t *testing.T) {
	sess := newStallingClientSession(t)
	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 1), time.Now())

	var wrote atomic.Bool
	// Replace the browser write with a sink that blocks for 2s, then records
	// that it was reached. This is the stalled-browser condition, made
	// deterministic so the test measures the dispatch, not the OS buffers.
	sess.clientWrite = func(gemini.ServerMessage) error {
		time.Sleep(2 * time.Second)
		wrote.Store(true)
		return nil
	}

	data := gemini.LearningFeedbackData{
		Status:        "corrected",
		Original:      strings.Repeat("word ", 4000),
		CorrectedFull: strings.Repeat("word ", 4000) + "!",
	}

	start := time.Now()
	sess.dispatchLearningFeedback(data)
	elapsed := time.Since(start)

	if elapsed > 100*time.Millisecond {
		t.Fatalf("dispatch waited %v; Kai's audio would stall behind the correction", elapsed)
	}
	if wrote.Load() {
		t.Fatal("dispatch must not perform the write inline")
	}
}
