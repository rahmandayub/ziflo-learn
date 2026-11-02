// backend/internal/session/enhancement_dispatch_test.go
package session

// Two-event delivery and rollout gating, at the session layer.
//
// These are the properties that make the enhancement "non-blocking": the
// correction frame is written first, it announces whether a second frame is
// coming, and the second frame is addressed to the same turn. They are tested
// here rather than end-to-end because the second call goes to the provider.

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

func newCaptureSession(t *testing.T, cfg *config.Config) (*Session, chan gemini.ServerMessage) {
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
			_, b, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var sm gemini.ServerMessage
			if json.Unmarshal(b, &sm) == nil {
				received <- sm
			}
		}
	}))
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { clientConn.Close() })

	return NewSession(clientConn, cfg, "English", "Intermediate", "Aoede", "Kai", ""), received
}

// freshLimiter isolates budget state between tests: the shared process
// limiter must not leak admission across cases.
func useFreshLimiter(t *testing.T, sess *Session) {
	t.Helper()
	sess.SetLimiter(gemini.NewPerKeyLimiter(gemini.RateLimitConfig{}))
}

func waitFrame(t *testing.T, ch chan gemini.ServerMessage, want string) gemini.ServerMessage {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-ch:
			if msg.Type == want {
				return msg
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q", want)
		}
	}
}

func TestCorrectionFrameAnnouncesNoSecondEventOnV1(t *testing.T) {
	// The shipped default must look exactly as it did before this change.
	sess, received := newCaptureSession(t, &config.Config{})
	sess.handleLearningFeedbackForTurn(7, gemini.LearningFeedbackData{
		Status: "corrected", Original: "I go", CorrectedFull: "I went",
	})

	msg := waitFrame(t, received, "learning_feedback")
	if msg.EnhancementPending {
		t.Error("v1 must not announce an enhancement frame")
	}
	if msg.Enhancement != nil {
		t.Error("v1 must not carry an enhancement")
	}
	if msg.TurnID != 7 {
		t.Errorf("turn id = %d, want 7", msg.TurnID)
	}
}

func TestCorrectionFrameAnnouncesSecondEventOnV2CleanTurn(t *testing.T) {
	// v2, default trigger, clean turn: the correction goes out immediately and
	// says a second frame is coming. The enhancement itself is not awaited
	// here (it would need a provider); the ordering is what matters.
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: config.EnhancementTriggerMismatch,
	}
	sess, received := newCaptureSession(t, cfg)
	useFreshLimiter(t, sess)
	sess.SetStyleSuggestions(true)
	if sess.feedbackProfile != gemini.FeedbackProfileV2 {
		t.Fatalf("session profile = %q, want v2", sess.feedbackProfile)
	}

	done := make(chan struct{})
	go func() {
		sess.handleLearningFeedbackForTurn(3, gemini.LearningFeedbackData{
			Status: "correct", Original: "Give me the menu.", CorrectedFull: "Give me the menu.",
		})
		close(done)
	}()

	// The correction must not wait for the enhancement.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handleLearningFeedbackForTurn blocked; the correction is not decoupled from the enhancement")
	}

	msg := waitFrame(t, received, "learning_feedback")
	if !msg.EnhancementPending {
		t.Error("a clean v2 turn should announce a pending enhancement")
	}
	if msg.Status != "correct" {
		t.Errorf("status = %q, want correct", msg.Status)
	}
}

func TestCorrectedTurnSkipsEnhancementUnderDefaultTrigger(t *testing.T) {
	// Default policy: a corrected turn already has the learner's attention.
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: config.EnhancementTriggerMismatch,
	}
	sess, received := newCaptureSession(t, cfg)
	sess.handleLearningFeedbackForTurn(4, gemini.LearningFeedbackData{
		Status: "corrected", Original: "I go", CorrectedFull: "I went",
	})

	msg := waitFrame(t, received, "learning_feedback")
	if msg.EnhancementPending {
		t.Error("a corrected turn must not announce an enhancement under the mismatch trigger")
	}
}

func TestNotApplicableTurnSkipsEnhancement(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: string(gemini.EnhancementAlways),
	}
	sess, received := newCaptureSession(t, cfg)
	sess.handleLearningFeedbackForTurn(5, gemini.LearningFeedbackData{
		Status: "not_applicable", Original: "I'm stuck", CorrectedFull: "I'm stuck",
	})

	msg := waitFrame(t, received, "learning_feedback")
	if msg.EnhancementPending {
		t.Error("a help request must never get a style critique")
	}
}

func TestEmptyOriginalSkipsEnhancement(t *testing.T) {
	cfg := &config.Config{
		FeedbackProfile:    gemini.FeedbackProfileV2,
		EnhancementTrigger: string(gemini.EnhancementAlways),
	}
	sess, received := newCaptureSession(t, cfg)
	sess.handleLearningFeedbackForTurn(6, gemini.LearningFeedbackData{
		Status: "correct", Original: "   ", CorrectedFull: "   ",
	})

	msg := waitFrame(t, received, "learning_feedback")
	if msg.EnhancementPending {
		t.Error("an empty utterance must not start an enhancement call")
	}
}

// --- rollout and kill switch ------------------------------------------------

func TestResolveFeedbackProfilePrecedence(t *testing.T) {
	cases := []struct {
		name string
		cfg  *config.Config
		want string
	}{
		{"default is v1", &config.Config{}, ""},
		{"explicit v2", &config.Config{FeedbackProfile: gemini.FeedbackProfileV2}, gemini.FeedbackProfileV2},
		{"rollout 0 is v1", &config.Config{FeedbackRollout: 0}, ""},
		{"rollout 100 is v2", &config.Config{FeedbackRollout: 100}, gemini.FeedbackProfileV2},
		{
			"kill switch beats explicit v2",
			&config.Config{FeedbackProfile: gemini.FeedbackProfileV2, FeedbackKillSwitch: true},
			"",
		},
		{
			"kill switch beats rollout",
			&config.Config{FeedbackRollout: 100, FeedbackKillSwitch: true},
			"",
		},
	}
	for _, c := range cases {
		if got := resolveFeedbackProfile(c.cfg, "sess-abc"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestResolveFeedbackProfileIsStablePerSession(t *testing.T) {
	// A session must not flip arms between turns, or the A/B is unmeasurable
	// and the learner sees an inconsistent contract.
	cfg := &config.Config{FeedbackRollout: 50}
	first := resolveFeedbackProfile(cfg, "session-xyz")
	for i := 0; i < 20; i++ {
		if got := resolveFeedbackProfile(cfg, "session-xyz"); got != first {
			t.Fatalf("profile changed between calls: %q then %q", first, got)
		}
	}
}

func TestResolveFeedbackProfileSplitsRoughlyInHalf(t *testing.T) {
	// Not a statistical test: it catches an off-by-one that would send every
	// session to one arm (e.g. always comparing 0 < rollout).
	cfg := &config.Config{FeedbackRollout: 50}
	v2 := 0
	const n = 400
	for i := 0; i < n; i++ {
		if resolveFeedbackProfile(cfg, newSessionID()) == gemini.FeedbackProfileV2 {
			v2++
		}
	}
	// Expect ~50%; allow a wide band because the hash is small.
	if v2 < n*30/100 || v2 > n*70/100 {
		t.Errorf("rollout 50 sent %d/%d sessions to v2, expected roughly half", v2, n)
	}
}

func TestNilConfigStaysOnV1(t *testing.T) {
	if got := resolveFeedbackProfile(nil, "x"); got != "" {
		t.Errorf("nil config = %q, want v1", got)
	}
}
