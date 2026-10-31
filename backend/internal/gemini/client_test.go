// backend/internal/gemini/client_test.go
package gemini

import (
	"testing"
)

func TestReportLearningFeedbackToolDeclaration(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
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
