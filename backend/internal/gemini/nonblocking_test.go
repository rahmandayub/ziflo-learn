// backend/internal/gemini/nonblocking_test.go
package gemini

import (
	"encoding/json"
	"testing"
)

// declarationFor builds the setup frame for a mode and returns the
// report_learning_feedback declaration as it would appear on the wire.
func declarationFor(t *testing.T, mode string) map[string]any {
	t.Helper()
	c := NewClient("key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	c.SetCorrectionMode(mode)
	raw, err := json.Marshal(c.buildSetupMessage("English", "Intermediate", "", "Kai", "", ""))
	if err != nil {
		t.Fatalf("marshal setup: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal setup: %v", err)
	}
	setup := parsed["setup"].(map[string]any)
	tools := setup["tools"].([]any)
	decls := tools[0].(map[string]any)["functionDeclarations"].([]any)
	return decls[0].(map[string]any)
}

// NON_BLOCKING is the whole point of the flag: without it on the wire the
// model waits for the tool result before speaking.
func TestNonBlockingModeDeclaresBehavior(t *testing.T) {
	decl := declarationFor(t, "nonblocking")
	if got := decl["behavior"]; got != FunctionBehaviorNonBlocking {
		t.Fatalf("declaration must carry behavior=%s, got %v", FunctionBehaviorNonBlocking, got)
	}
}

// The default must stay byte-identical to the previous contract: no behavior
// field at all, so nothing changes for anyone who did not opt in.
func TestBlockingModeOmitsBehavior(t *testing.T) {
	decl := declarationFor(t, "blocking")
	if got, present := decl["behavior"]; present {
		t.Fatalf("blocking mode must not declare behavior, got %v", got)
	}
	decl = declarationFor(t, "")
	if got, present := decl["behavior"]; present {
		t.Fatalf("unset mode must not declare behavior, got %v", got)
	}
}

// scheduling belongs to FunctionResponse itself, NOT inside `response`.
// Nesting it there is silently ignored, which makes the model speak the
// correction out loud instead of staying silent.
func TestSchedulingIsTopLevelOnFunctionResponse(t *testing.T) {
	fr := FunctionResponse{
		ID:         "1",
		Name:       "report_learning_feedback",
		Response:   map[string]interface{}{"status": "ok"},
		Scheduling: SchedulingSilent,
	}
	raw, err := json.Marshal(fr)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if wire["scheduling"] != SchedulingSilent {
		t.Errorf("scheduling must be a top-level field, got %v", wire["scheduling"])
	}
	if inner, ok := wire["response"].(map[string]any); ok {
		if _, nested := inner["scheduling"]; nested {
			t.Error("scheduling must not be nested inside response; it is ignored there")
		}
	}
}

// An empty scheduling must not be serialised at all, so blocking mode keeps
// its exact previous payload.
func TestEmptySchedulingIsOmitted(t *testing.T) {
	raw, err := json.Marshal(FunctionResponse{ID: "1", Response: map[string]interface{}{"status": "ok"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire map[string]any
	json.Unmarshal(raw, &wire)
	if _, present := wire["scheduling"]; present {
		t.Error("empty scheduling must be omitted from the wire")
	}
}

// The mode is a session-level contract: an unknown mode must fall back to
// blocking rather than silently enabling the experimental path.
func TestNonBlockingHelpersOnlyForNonBlockingMode(t *testing.T) {
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
	for _, mode := range []string{"", "blocking", "sidecar", "nonsense"} {
		c.SetCorrectionMode(mode)
		if c.nonBlockingCorrections() {
			t.Errorf("mode %q must not enable non-blocking declarations", mode)
		}
	}
	c.SetCorrectionMode("nonblocking")
	if !c.nonBlockingCorrections() {
		t.Error("nonblocking mode must enable non-blocking declarations")
	}
}
