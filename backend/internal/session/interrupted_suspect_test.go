// backend/internal/session/interrupted_suspect_test.go
package session

import (
	"strings"
	"testing"
	"time"
)

// A Gemini `interrupted` that the client's own barge-in gate never flagged
// (no `interrupt` frame for the live AI turn) is a suspected false barge-in:
// echo or noise that passed the provider's VAD but not the client's speech
// gate. Counts and ids only: never audio, never text.
func TestGeminiInterruptedWithoutClientGateCountsSuspect(t *testing.T) {
	sess, _ := newTestSession(t)
	now := time.Now()
	buf := captureLogs(sess)

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	sess.noteTurnAudio()

	if got := sess.interruptSuspectTotal(); got != 0 {
		t.Fatalf("suspect counter must start at zero, got %d", got)
	}
	sess.noteGeminiInterrupted()

	if got := sess.interruptTotal(); got != 1 {
		t.Fatalf("every provider interrupted must count, got %d", got)
	}
	if got := sess.interruptSuspectTotal(); got != 1 {
		t.Fatalf("ungated interrupted must count suspect, got %d", got)
	}
	if out := buf.String(); !strings.Contains(out, "turn.interrupted_suspect") {
		t.Fatalf("suspect barge-in must log a warn line, got:\n%s", out)
	}
	if out := buf.String(); strings.Contains(out, "AA==") || strings.Contains(out, "wave") {
		t.Fatalf("suspect log must carry counts only, got:\n%s", out)
	}
}

// A client-flagged barge-in followed by the provider's interrupted is a real
// interruption, not a suspect one.
func TestClientGatedInterruptedIsNotSuspect(t *testing.T) {
	sess, _ := newTestSession(t)
	now := time.Now()
	buf := captureLogs(sess)

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	sess.noteTurnAudio()
	sess.handleClientMessage(clientMsg(t, "interrupt"), now)
	sess.noteGeminiInterrupted()

	if got := sess.interruptTotal(); got != 1 {
		t.Fatalf("interrupted must count, got %d", got)
	}
	if got := sess.interruptSuspectTotal(); got != 0 {
		t.Fatalf("gated interrupted must not count suspect, got %d", got)
	}
	if out := buf.String(); strings.Contains(out, "turn.interrupted_suspect") {
		t.Fatalf("gated interrupted must not log a suspect line, got:\n%s", out)
	}
}

// The turn boundary resets the gate: an interrupted after the AI turn closed
// starts fresh and counts suspect again.
func TestSuspectFlagResetsAtTurnComplete(t *testing.T) {
	sess, _ := newTestSession(t)
	now := time.Now()

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	sess.noteTurnAudio()
	sess.handleClientMessage(clientMsg(t, "interrupt"), now)
	sess.noteGeminiInterrupted()
	sess.handleTurnComplete()
	sess.noteGeminiInterrupted()

	if got := sess.interruptSuspectTotal(); got != 1 {
		t.Fatalf("post-boundary interrupted must count suspect, got %d", got)
	}
}

// The timeline carries the interruption flags so a split answer can be
// investigated from the turn.timeline line alone.
func TestInterruptedFlagsRideTheTurnTimeline(t *testing.T) {
	sess, _ := newTestSession(t)
	now := time.Now()
	buf := captureLogs(sess)

	sess.handleClientMessage(clientMsg(t, "turn_start"), now)
	sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	sess.noteTurnAudio()
	sess.noteGeminiInterrupted()
	sess.handleTurnComplete()

	out := buf.String()
	if !strings.Contains(out, "had_interrupted") || !strings.Contains(out, "suspect_interrupted") {
		t.Fatalf("timeline must carry interruption flags, got:\n%s", out)
	}
}
