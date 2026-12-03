// backend/internal/gemini/client_test.go
package gemini

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReportLearningFeedbackToolDeclaration(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-4-live", "Aoede", ClientCallbacks{})
	tools := client.buildTools()

	if len(tools) != 1 {
		t.Fatalf("Expected 1 tool declared, got %d", len(tools))
	}
	if len(tools[0].FunctionDeclarations) != 1 {
		t.Fatalf("Expected 1 function declaration, got %d", len(tools[0].FunctionDeclarations))
	}
	decl := tools[0].FunctionDeclarations[0]
	if decl.Name != "report_learning_feedback" {
		t.Errorf("Expected tool name 'report_learning_feedback', got %s", decl.Name)
	}
	if decl.Parameters == nil || decl.Parameters.Properties["original"].Type != "STRING" {
		t.Error("Missing 'original' parameter in tool declaration")
	}
	if decl.Parameters.Properties["replacement"].Type != "STRING" {
		t.Error("Missing 'replacement' parameter in tool declaration")
	}
	if decl.Parameters.Properties["feedback"].Type != "STRING" {
		t.Error("Missing 'feedback' parameter in tool declaration")
	}
	suggProp, ok := decl.Parameters.Properties["suggestions"]
	if !ok || suggProp.Type != "OBJECT" {
		t.Fatal("Missing or invalid 'suggestions' parameter in tool declaration")
	}
	if suggProp.Properties == nil || suggProp.Properties["stage_1"].Type != "ARRAY" {
		t.Error("Missing 'stage_1' array in suggestions schema")
	}
	if suggProp.Properties["stage_2"].Type != "ARRAY" {
		t.Error("Missing 'stage_2' array in suggestions schema")
	}
	if suggProp.Properties["stage_3"].Type != "ARRAY" {
		t.Error("Missing 'stage_3' array in suggestions schema")
	}
}

func TestSanitizeOriginalPunctuation(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"go.", "go"},
		{",market", "market"},
		{"went!", "went"},
		{" buy ", "buy"},
		{"don't", "don't"},     // keep apostrophe
		{"'go'", "go"},         // boundary single quotes
		{"‘went’", "went"},     // unicode curly single quotes
		{"“market”", "market"}, // unicode curly double quotes
		{"\"buy\"", "buy"},
	}

	for _, c := range cases {
		out := sanitizeOriginal(c.input)
		if out != c.expected {
			t.Errorf("sanitizeOriginal(%q) = %q; expected %q", c.input, out, c.expected)
		}
	}
}

func TestPedagogicalRules(t *testing.T) {
	prompt := BuildSystemPrompt("English", "Intermediate", "", "Kai", "")

	// Check parts of speech requirement
	if !strings.Contains(prompt, "adjective/adverb or noun/verb") {
		t.Error("System prompt must require stating both word classes for adjective/adverb or noun/verb confusion")
	}

	// Check fallback rule
	if !strings.Contains(prompt, "Changed 'indoor' to 'indoors'") {
		t.Error("System prompt must include fallback example describing what changed")
	}

	// Check stage 1 hint rule
	if !strings.Contains(prompt, "Never format stage 1 as a first-person quoted sentence") {
		t.Error("System prompt must require stage 1 to be hints/ideas and not first-person quoted sentences")
	}
}

func TestBuildSetupMessageIncludesContextWindowCompression(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-4-live", "Aoede", ClientCallbacks{})
	msg := client.buildSetupMessage("English", "Intermediate", "", "Kai", "handle-123", "travel")
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal setup: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal setup: %v", err)
	}
	setup, ok := decoded["setup"].(map[string]any)
	if !ok {
		t.Fatalf("missing setup object in %s", raw)
	}
	cwc, ok := setup["contextWindowCompression"].(map[string]any)
	if !ok {
		t.Fatalf("missing contextWindowCompression in %s", raw)
	}
	if _, ok := cwc["slidingWindow"].(map[string]any); !ok {
		t.Fatalf("missing slidingWindow in %v", cwc)
	}
}

func TestBuildSetupMessagePlacesThinkingAndAffectiveInGenerationConfig(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-4-live", "Aoede", ClientCallbacks{})
	client.SetThinkingLevel("MINIMAL")
	client.SetEnableAffectiveDialog(true)

	msg := client.buildSetupMessage("English", "Intermediate", "", "Kai", "", "")
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal setup: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal setup: %v", err)
	}
	setup := decoded["setup"].(map[string]any)
	if _, exists := setup["thinkingConfig"]; exists {
		t.Fatalf("thinkingConfig must not be at top-level setup: %s", raw)
	}
	if _, exists := setup["enableAffectiveDialog"]; exists {
		t.Fatalf("enableAffectiveDialog must not be at top-level setup: %s", raw)
	}
	genCfg, ok := setup["generationConfig"].(map[string]any)
	if !ok {
		t.Fatalf("missing generationConfig in %s", raw)
	}
	tc, ok := genCfg["thinkingConfig"].(map[string]any)
	if !ok || tc["thinkingLevel"] != "MINIMAL" {
		t.Fatalf("expected generationConfig.thinkingConfig.thinkingLevel=MINIMAL, got %v", genCfg["thinkingConfig"])
	}
	if genCfg["enableAffectiveDialog"] != true {
		t.Fatalf("expected generationConfig.enableAffectiveDialog=true, got %v", genCfg["enableAffectiveDialog"])
	}
}

func TestRepeatLoopSuppressorTripsOnRepeatedFullSentenceAndResetsOnTurnEnd(t *testing.T) {
	c := NewClient("dummy-key", "models/gemini-4-live", "Aoede", ClientCallbacks{})

	if sup, tripped := c.recordOutputTranscriptFragment("That sounds like a wonderful morning routine! "); sup || tripped {
		t.Fatalf("first sentence must not trip loop suppressor (sup=%v tripped=%v)", sup, tripped)
	}
	if sup, tripped := c.recordOutputTranscriptFragment("What did you eat for breakfast?"); sup || tripped {
		t.Fatalf("second distinct sentence must not trip loop suppressor (sup=%v tripped=%v)", sup, tripped)
	}
	if sup, tripped := c.recordOutputTranscriptFragment(" That sounds like a wonderful morning routine!"); !sup || !tripped {
		t.Fatalf("repeated full sentence must trip loop suppressor (sup=%v tripped=%v)", sup, tripped)
	}
	if !c.isTutorLoopSuppressed() {
		t.Fatalf("isTutorLoopSuppressed must be true after repeat loop")
	}
	if c.shouldForwardTutorText("What did you eat for breakfast?") {
		t.Fatalf("shouldForwardTutorText must return false while loopSuppressed")
	}

	c.resetTutorTurnState()
	if c.isTutorLoopSuppressed() {
		t.Fatalf("resetTutorTurnState must clear loopSuppressed")
	}
	if sup, _ := c.recordOutputTranscriptFragment("That sounds like a wonderful morning routine! "); sup {
		t.Fatalf("new turn must allow the sentence again")
	}
}

func TestBuildSessionSystemPromptPreservesProfileAndRules(t *testing.T) {
	c := NewClient("dummy-key", "models/gemini-4-live", "Aoede", ClientCallbacks{})
	c.SetCorrectionMode("nonblocking")
	c.SetAccentContext("en-US", "American English", "Natural US pronunciation.", "Warm and encouraging.")
	v1Prompt := c.BuildSessionSystemPrompt("English", "Intermediate", "", "Maya", "Travel")
	for _, want := range []string{
		"Warm and encouraging.",
		"Accent & Pronunciation: American English.",
		"Speak-first rule:",
		"Pedagogical Tool Rules (English Learning MVP):",
	} {
		if !strings.Contains(v1Prompt, want) {
			t.Fatalf("expected v1 prompt to contain %q", want)
		}
	}

	c.SetFeedbackProfile(FeedbackProfileV2)
	v2Prompt := c.BuildSessionSystemPrompt("English", "Intermediate", "", "Maya", "Travel")
	if strings.Contains(v2Prompt, "Pedagogical Tool Rules (English Learning MVP):") {
		t.Fatalf("v2 prompt should replace v1 rules")
	}
	if !strings.Contains(v2Prompt, "Feedback Tool Rules v2") {
		t.Fatalf("expected v2 prompt to contain v2 rules")
	}
	if !strings.Contains(v2Prompt, "Speak-first rule:") {
		t.Fatalf("expected v2 prompt to preserve Speak-first rule")
	}
}
