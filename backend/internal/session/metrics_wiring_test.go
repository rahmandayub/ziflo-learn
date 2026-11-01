// backend/internal/session/metrics_wiring_test.go
package session

import (
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/obs"
)

// Starting a turn must be counted so the completion rate is computable.
func TestTurnStartIsCounted(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())

	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())

	var b strings.Builder
	sess.metrics.Registry().Render(&b)
	if !strings.Contains(b.String(), "ziflo_turn_started_total 1") {
		t.Errorf("turn start not counted:\n%s", b.String())
	}
}

// A cancelled turn must be counted as suppressed, so "abort worked" is
// distinguishable from "suppression leaked".
func TestTurnCancelIsCountedAsSuppressed(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())

	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_cancel", 1), time.Now())

	var b strings.Builder
	sess.metrics.Registry().Render(&b)
	if !strings.Contains(b.String(), "ziflo_turn_suppressed_total 1") {
		t.Errorf("cancel not counted:\n%s", b.String())
	}
}

// A session with no metrics injected must still work (tests, embedders).
func TestSessionWithoutMetricsDoesNotPanic(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = nil

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("nil metrics must be safe: %v", r)
		}
	}()
	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 1), time.Now())
}

// Closing a session must record its lifetime and release the live gauge, so
// "sessions active" does not drift upward forever.
func TestSessionCloseRecordsDuration(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())
	sess.metrics.SessionOpened()

	sess.Close()

	var b strings.Builder
	sess.metrics.Registry().Render(&b)
	out := b.String()
	if !strings.Contains(out, "ziflo_session_duration_seconds_count 1") {
		t.Errorf("close must record duration:\n%s", out)
	}
	if !strings.Contains(out, "ziflo_sessions_active 0") {
		t.Errorf("close must decrement the gauge:\n%s", out)
	}
}

// Close is idempotent; a double close must not double-count.
func TestDoubleCloseDoesNotDoubleCount(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())
	sess.metrics.SessionOpened()

	sess.Close()
	sess.Close()

	var b strings.Builder
	sess.metrics.Registry().Render(&b)
	if !strings.Contains(b.String(), "ziflo_session_duration_seconds_count 1") {
		t.Errorf("double close double-counted:\n%s", b.String())
	}
}

// The core UX metric: time from the user finishing speech to the first output
// audio. It must be observed exactly once per turn.
func TestTurnLatencyRecordedOnFirstAudio(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())

	sess.handleClientMessage(turnMsg(t, "turn_start", 1), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 1), time.Now())
	// First audio chunk of the reply.
	sess.markFirstAudio()
	// A second chunk in the same turn must not observe again.
	sess.markFirstAudio()

	var b strings.Builder
	sess.metrics.Registry().Render(&b)
	out := b.String()
	if !strings.Contains(out, "ziflo_turn_latency_seconds_count 1") {
		t.Errorf("expected exactly one latency observation:\n%s", out)
	}
}
