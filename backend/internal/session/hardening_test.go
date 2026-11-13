package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
)

// A silent client must not keep a Gemini session alive forever: the read loop
// only re-checks the clock when a frame arrives, so the limit needs its own
// timer.
func TestSessionLifetimeTimerClosesSilentSession(t *testing.T) {
	s, _ := newTestSession(t)
	s.armLifetimeLimit(20 * time.Millisecond)

	deadline := time.Now().Add(2 * time.Second)
	for !s.isSessionClosed() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !s.isSessionClosed() {
		t.Fatal("session must close after its lifetime even when the client sends nothing")
	}
}

// The provider read loop must never wait for a correction retry: a stalled
// retry would delay the next turn's audio and its barge-in frames.
func TestHandleTurnCompleteDoesNotBlockOnRetry(t *testing.T) {
	s, _ := newTestSession(t)
	s.feedbackProfile = gemini.FeedbackProfileV2

	s.tlMu.Lock()
	s.timeline = &turnTimeline{turnID: 1, hadAudio: true}
	s.tlMu.Unlock()
	s.userTranscriptMu.Lock()
	s.turnUserTranscript = "I goes home yesterday"
	s.userTranscriptMu.Unlock()

	release := make(chan struct{})
	started := make(chan struct{})
	var once = make(chan struct{}, 1)
	once <- struct{}{}
	s.feedbackRetryRunner = func(ctx context.Context, turnID int, text string) gemini.TurnResult {
		select {
		case <-once:
			close(started)
		default:
		}
		<-release
		return gemini.TurnResult{StopReason: "blocked"}
	}

	done := make(chan struct{})
	go func() {
		s.handleTurnComplete()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handleTurnComplete blocked on the feedback retry")
	}
	close(release)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("retry was never dispatched")
	}
}

// A crafted turn id must not be adopted verbatim.
func TestAdoptTurnIDRejectsAbsurdClientID(t *testing.T) {
	s, _ := newTestSession(t)
	s.nextTurnID()
	got := s.adoptTurnID(1 << 40)
	if got > maxClientTurnID {
		t.Fatalf("adoptTurnID accepted %d, cap is %d", got, maxClientTurnID)
	}
	if s.currentTurnID() != got {
		t.Fatalf("turn sequence = %d, want %d", s.currentTurnID(), got)
	}
}

// The barge-in source is attacker-controlled JSON; it must not be able to
// forge a log line or flood the log.
func TestBargeInSourceIsSanitized(t *testing.T) {
	if got := bargeInSource(map[string]any{"source": "a\nb"}); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("source must not carry newlines, got %q", got)
	}
	if got := bargeInSource(map[string]any{"source": strings.Repeat("x", 500)}); len(got) > 64 {
		t.Fatalf("source must be bounded, got %d chars", len(got))
	}
	if got := bargeInSource(map[string]any{"source": 42}); got != "" {
		t.Fatalf("non-string source must be ignored, got %q", got)
	}
	if got := bargeInSource(nil); got != "" {
		t.Fatalf("nil data must be ignored, got %q", got)
	}
}
