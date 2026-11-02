// backend/internal/session/dial_redaction_test.go
package session

// A dial/connect failure can echo the full Live endpoint including the
// `?key=` query string. That material must be redacted in all three places a
// human or scraper can see it: server logs, the client notice, and telemetry.
// The notice itself is a static user-safe sentence; the test pins that the
// error argument never leaks into it.

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/obs"
)

// fakeKey builds a realistic-length key without committing a literal
// key-shaped string (the repo grep script stays green).
func fakeKey() string {
	return "AIza" + strings.Repeat("F", 31)
}

func TestDialErrorWithFullKeyURLIsRedactedEverywhere(t *testing.T) {
	sess, received := newSessionWithClient(t)
	key := fakeKey()
	dialErr := errors.New("failed to dial Gemini Live API: dial wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent?key=" + key + "&x=1: i/o timeout")

	// Wire a metrics set so the telemetry assertion reads the real registry.
	reg := obs.NewRegistry()
	sess.SetMetrics(obs.NewZifloMetrics(reg))

	out := captureSessionLog(t, sess, func() {
		sess.sendClientError("upstream_unavailable", "Failed to connect to the tutor service. Please retry.", dialErr)
		sess.metrics.GeminiError("api")
	})

	// 1. Server logs: no key material, redaction marker present.
	if strings.Contains(out, key) {
		t.Errorf("API key leaked into server log: %s", out)
	}
	if !strings.Contains(out, "[REDACTED") {
		t.Errorf("expected a redaction marker in the server log, got: %s", out)
	}

	// 2. Client notice: static user-safe copy, never the error text.
	select {
	case msg := <-received:
		if strings.Contains(msg.Message, key) || strings.Contains(msg.Message, "key=") {
			t.Errorf("key material leaked into the client notice: %q", msg.Message)
		}
		if msg.Message == "" {
			t.Error("a user-safe notice is required")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the error frame")
	}

	// 3. Telemetry: codes and counts only, no key material.
	var sb strings.Builder
	if err := reg.Render(&sb); err != nil {
		t.Fatalf("render metrics: %v", err)
	}
	if strings.Contains(sb.String(), key) {
		t.Errorf("API key leaked into telemetry: %s", sb.String())
	}
}
