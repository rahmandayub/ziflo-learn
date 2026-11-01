// backend/internal/session/panic_test.go
package session

import (
	"bytes"
	"strings"
	"testing"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/obs"
)

// A panic inside a session goroutine must be contained: in Go, an unrecovered
// panic in ANY goroutine terminates the whole process, so one user's bad state
// would drop every other live call (DEBUGGING-STANDARDS ERR-7).
func TestSafeGoRecoversPanic(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newTestSession(t)
	sess.cfg = &config.Config{Debug: false}
	sess.log = obs.NewLoggerWithWriter(&buf, false)

	done := make(chan struct{})
	sess.safeGo("test.panic", func() {
		panic("boom")
	}, func() { close(done) })

	<-done // would hang forever if the panic killed the goroutine silently

	out := buf.String()
	if !strings.Contains(out, "session.panic") {
		t.Errorf("panic must be logged as session.panic, got: %s", out)
	}
	if !strings.Contains(out, "boom") {
		t.Errorf("panic value must be recorded, got: %s", out)
	}
	if !strings.Contains(out, "stack") {
		t.Errorf("panic must record a stack for diagnosis, got: %s", out)
	}
}

// The cleanup must still run when the body panics, so the socket and Gemini
// client are released rather than leaked.
func TestSafeGoRunsCleanupOnPanic(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.log = obs.Noop()

	cleaned := false
	done := make(chan struct{})
	sess.safeGo("test.panic", func() {
		panic("boom")
	}, func() { cleaned = true; close(done) })

	<-done
	if !cleaned {
		t.Error("cleanup must run even when the body panics")
	}
}

// The normal path must not be perturbed: cleanup runs once, no panic log.
func TestSafeGoNormalPath(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newTestSession(t)
	sess.log = obs.NewLoggerWithWriter(&buf, false)

	ran := false
	done := make(chan struct{})
	sess.safeGo("test.ok", func() { ran = true }, func() { close(done) })

	<-done
	if !ran {
		t.Error("body must run")
	}
	if strings.Contains(buf.String(), "session.panic") {
		t.Errorf("no panic must be logged on the happy path, got: %s", buf.String())
	}
}

// Panic detail must be redacted like any other record: a panic value can embed
// request data.
func TestSafeGoRedactsPanicValue(t *testing.T) {
	var buf bytes.Buffer
	sess, _ := newTestSession(t)
	sess.log = obs.NewLoggerWithWriter(&buf, false)

	done := make(chan struct{})
	sess.safeGo("test.panic", func() {
		panic("failed with api_key=SECRET123")
	}, func() { close(done) })

	<-done
	out := buf.String()
	if !strings.Contains(out, "session.panic") {
		t.Fatalf("expected a panic record, got: %s", out)
	}
	// The sink redacts the `api_key` key, but this is a free-form panic string,
	// so the session must scrub it before logging.
	if strings.Contains(out, "SECRET123") {
		t.Errorf("panic value leaked a secret: %s", out)
	}
}
