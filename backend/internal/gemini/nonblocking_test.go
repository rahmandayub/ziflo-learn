// backend/internal/gemini/nonblocking_test.go
package gemini

import (
	"encoding/json"
	"strings"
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

// There is exactly one nonblocking contract: SILENT scheduling, always. The
// WHEN_IDLE variant wedged the session (one tool call, then silence) and the
// instruction-less SILENT variant muted every turn; neither is reachable.
func TestResolvedSchedulingIsAlwaysSilent(t *testing.T) {
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
	c.SetCorrectionMode("nonblocking")
	if got := c.ResolvedScheduling(); got != SchedulingSilent {
		t.Errorf("nonblocking scheduling must be SILENT, got %q", got)
	}
}

func TestResolvedSchedulingBlockingIsEmpty(t *testing.T) {
	for _, mode := range []string{"", "blocking", "nonsense"} {
		c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
		c.SetCorrectionMode(mode)
		if got := c.ResolvedScheduling(); got != "" {
			t.Errorf("mode %q must resolve no scheduling, got %q", mode, got)
		}
		// A removed sidecar value must fall back to blocking, never resurrect
		// a third contract.
		c.SetCorrectionMode("sidecar")
		if got := c.ResolvedScheduling(); got != "" {
			t.Errorf("removed sidecar value must resolve no scheduling, got %q", got)
		}
	}
}

// The speak-first rule rides with nonblocking mode unconditionally: it is
// what keeps SILENT turns talking, so it cannot be a separate flag that an
// operator forgets to set.
func TestSpeakFirstIsBakedIntoNonblocking(t *testing.T) {
	const sentence = "Always speak your reply first, then call the grammar tool."
	c := NewClient("key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})

	msg := c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	assertPromptNotContains(t, msg, sentence)

	c.SetCorrectionMode("nonblocking")
	msg = c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	assertPromptContains(t, msg, sentence)

	// The rule must not smuggle NON_BLOCKING into a blocking session, and
	// blocking sessions must never carry the rule.
	c.SetCorrectionMode("blocking")
	msg = c.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	assertPromptNotContains(t, msg, sentence)
	for _, tool := range c.buildTools() {
		for _, decl := range tool.FunctionDeclarations {
			if decl.Behavior != "" {
				t.Errorf("blocking must declare no behavior, got %q", decl.Behavior)
			}
		}
	}
}

// The blocking read-aloud fix: the prompt must forbid reciting the corrected
// sentence anywhere (examples, suggestions, quotes), because the scaffold
// rules otherwise teach the model to voice corrections as "You can say...".
func TestBlockingPromptForbidsCorrectionSpeech(t *testing.T) {
	prompt := BuildSystemPrompt("English", "Intermediate", "", "Kai", "")
	for _, want := range []string{
		"never repeat the learner's corrected sentence aloud",
		"corrections live only in the learner's notes panel",
		"Never restate the learner's previous sentence in any stage",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("system prompt must contain %q", want)
		}
	}
}

func assertPromptContains(t *testing.T, msg BidiSetupMessage, want string) {
	t.Helper()
	if len(msg.Setup.SystemInstruction.Parts) == 0 {
		t.Fatalf("setup must carry a system instruction")
	}
	if got := msg.Setup.SystemInstruction.Parts[0].Text; !strings.Contains(got, want) {
		t.Errorf("system prompt must contain %q", want)
	}
}

func assertPromptNotContains(t *testing.T, msg BidiSetupMessage, unwanted string) {
	t.Helper()
	if got := msg.Setup.SystemInstruction.Parts[0].Text; strings.Contains(got, unwanted) {
		t.Errorf("system prompt must not contain %q", unwanted)
	}
}

// The wire still pins SILENT at the top level of FunctionResponse: nesting it
// inside `response` is silently ignored by the provider.
func TestNonblockingResponseSchedulingStaysTopLevel(t *testing.T) {
	c := NewClient("key", CanonicalModel, "Aoede", ClientCallbacks{})
	c.SetCorrectionMode("nonblocking")
	raw, err := json.Marshal(FunctionResponse{
		ID:         "1",
		Name:       "report_learning_feedback",
		Response:   map[string]any{"status": "ok"},
		Scheduling: c.ResolvedScheduling(),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if parsed["scheduling"] != SchedulingSilent {
		t.Errorf("scheduling must ride top-level as SILENT, got %v", parsed)
	}
	if resp, _ := parsed["response"].(map[string]any); resp["scheduling"] != nil {
		t.Error("scheduling must not be nested inside response")
	}
}
