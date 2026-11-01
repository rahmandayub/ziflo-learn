// backend/internal/session/debug_test.go
package session

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/obs"
)

// captureLog redirects the standard logger for the duration of fn.
func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prevOut := log.Writer()
	prevFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	}()
	fn()
	return buf.String()
}

// captureSessionLog redirects both the stdlib logger and the session's injected
// sink into one buffer, so tests assert on whatever the session actually
// emitted regardless of which path produced it.
func captureSessionLog(t *testing.T, sess *Session, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prevOut := log.Writer()
	prevFlags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	prevSink := sess.log
	sess.log = obs.NewLoggerWithWriter(&buf, sess.cfg != nil && sess.cfg.Debug)
	defer func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
		sess.log = prevSink
	}()
	fn()
	return buf.String()
}

func newDebugSession(t *testing.T, debug bool) (*Session, *recordingSender) {
	t.Helper()
	sess, sender := newTestSession(t)
	sess.cfg = &config.Config{Debug: debug}
	return sess, sender
}

func TestDebugOffEmitsNoDebugLines(t *testing.T) {
	sess, _ := newDebugSession(t, false)
	now := time.Now()

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(clientMsg(t, "turn_start"), now)
		sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	})

	if strings.Contains(out, "session.debug") {
		t.Errorf("debug off must emit no debug lines, got: %s", out)
	}
}

func TestDebugOnLogsActivityStartAndEndWithTurnID(t *testing.T) {
	sess, _ := newDebugSession(t, true)
	now := time.Now()

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(clientMsg(t, "turn_start"), now)
		sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
	})

	if !strings.Contains(out, "activityStart turn=1") {
		t.Errorf("expected activityStart with turn=1, got: %s", out)
	}
	if !strings.Contains(out, "activityEnd turn=1") {
		t.Errorf("expected activityEnd with turn=1, got: %s", out)
	}
}

func TestDebugOnLogsTurnCancel(t *testing.T) {
	sess, _ := newDebugSession(t, true)
	now := time.Now()

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(clientMsg(t, "turn_start"), now)
		sess.handleClientMessage(clientMsg(t, "turn_cancel"), now)
	})

	if !strings.Contains(out, "turn_cancel turn=1") {
		t.Errorf("expected turn_cancel log with turn id, got: %s", out)
	}
	if !strings.Contains(out, "reply suppressed") {
		t.Errorf("expected the cancel log to state the reply is suppressed, got: %s", out)
	}
}

func TestDebugOnLogsSuppressionReasonAndAge(t *testing.T) {
	sess, _ := newDebugSession(t, true)

	out := captureSessionLog(t, sess, func() {
		sess.setDiscardResponseReason(true, "turn_cancel")
		sess.logSuppressedReply("audio")
		sess.logSuppressedReply("turn_complete")
	})

	if !strings.Contains(out, `suppressed audio`) {
		t.Errorf("expected suppressed audio line, got: %s", out)
	}
	if !strings.Contains(out, `reason=\"turn_cancel\"`) {
		t.Errorf("expected the suppression reason in the log, got: %s", out)
	}
	if !strings.Contains(out, "age=") {
		t.Errorf("expected the suppression age in the log, got: %s", out)
	}
}

func TestDebugOnLogsInputTranscriptionDeltaAfterActivityEnd(t *testing.T) {
	sess, _ := newDebugSession(t, true)
	now := time.Now()

	out := captureSessionLog(t, sess, func() {
		sess.handleClientMessage(clientMsg(t, "turn_start"), now)
		sess.handleClientMessage(clientMsg(t, "turn_complete"), now)
		// Any input transcription now is a measurable delta after activityEnd.
		sess.logInputTranscriptionDelta("user", "hello there")
	})

	if !strings.Contains(out, "input transcript +") || !strings.Contains(out, "after activityEnd") {
		t.Errorf("expected an input-transcript delta line, got: %s", out)
	}
	if !strings.Contains(out, "chars=11") {
		t.Errorf("expected the transcript length, got: %s", out)
	}
	if strings.Contains(out, "hello there") {
		t.Errorf("transcript text must never be logged, got: %s", out)
	}
}

func TestDebugIgnoresModelTranscription(t *testing.T) {
	sess, _ := newDebugSession(t, true)

	out := captureSessionLog(t, sess, func() {
		sess.logInputTranscriptionDelta("kai", "a model sentence")
	})

	if strings.Contains(out, "input transcript") {
		t.Errorf("only input (user) transcription should be reported, got: %s", out)
	}
}

func TestDebugOffLogsNoTranscriptionDelta(t *testing.T) {
	sess, _ := newDebugSession(t, false)

	out := captureSessionLog(t, sess, func() {
		sess.logInputTranscriptionDelta("user", "hello")
	})

	if out != "" {
		t.Errorf("debug off must log nothing, got: %s", out)
	}
}
