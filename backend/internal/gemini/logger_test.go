// backend/internal/gemini/logger_test.go
package gemini

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"ziflo/backend/internal/obs"
)

// The client must emit through an injected sink so redaction applies and tests
// can assert on records (LOG-17, DEC-4).
func TestClientEmitsThroughInjectedLogger(t *testing.T) {
	var buf bytes.Buffer
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
	c.SetLogger(obs.NewLoggerWithWriter(&buf, false))

	c.logInfo("gemini.setup_complete", "resumed", false)

	out := buf.String()
	if out == "" {
		t.Fatal("expected the client to emit through the injected logger")
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rec); err != nil {
		t.Fatalf("sink must produce JSON, got %q", out)
	}
	if rec["event"] != "gemini.setup_complete" {
		t.Errorf("unexpected record: %v", rec)
	}
}

// A client built without an explicit sink must still be usable and must not
// panic on emit (tests construct clients directly).
func TestClientWithoutLoggerDoesNotPanic(t *testing.T) {
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("logging without a sink must not panic: %v", r)
		}
	}()
	c.logInfo("gemini.test", "n", 1)
	c.logDebug("gemini.debug", "n", 1)
}

// The provider error record must carry the stable fields, not the prose.
func TestProviderErrorLogRedactsProse(t *testing.T) {
	var buf bytes.Buffer
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
	c.SetLogger(obs.NewLoggerWithWriter(&buf, false))

	c.logError("gemini.api_error", "code", 429, "status", "RESOURCE_EXHAUSTED", "message", "quota exceeded for project ziflo")

	out := buf.String()
	if strings.Contains(out, "quota exceeded") {
		t.Errorf("provider prose leaked: %s", out)
	}
	if !strings.Contains(out, "RESOURCE_EXHAUSTED") {
		t.Errorf("stable status must survive, got: %s", out)
	}
}

// A transport error echoing the request URL must never print the key —
// through the injected sink or the stdlib fallback path.
func TestClientLogsScrubEmbeddedKeys(t *testing.T) {
	var buf bytes.Buffer
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
	c.SetLogger(obs.NewLoggerWithWriter(&buf, true))

	c.logError("gemini.connect_failed", "err", "dial wss://host/ws?key=AIzaSECRET&x=1: i/o timeout")
	c.logWarn("gemini.reconnect", "err", "token=tokSECRET expired")

	out := buf.String()
	for _, secret := range []string{"AIzaSECRET", "tokSECRET"} {
		if strings.Contains(out, secret) {
			t.Errorf("credential leaked through client logger: %q in %s", secret, out)
		}
	}
}
