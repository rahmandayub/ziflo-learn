package gemini

import (
	"testing"
)

func TestBuildFallbackSuggestionsByLevelAndStage(t *testing.T) {
	cases := []struct {
		level         string
		stage         int
		question      string
		expectedCount int
		hasID         bool
	}{
		{"Beginner", 1, "What did you do yesterday?", 1, true},
		{"Beginner", 2, "What did you do yesterday?", 2, true},
		{"Beginner", 3, "What did you do yesterday?", 2, true},
		{"Intermediate", 1, "What did you do yesterday?", 1, true},
		{"Intermediate", 2, "What did you do yesterday?", 3, true},
		{"Intermediate", 3, "What did you do yesterday?", 2, true},
		{"Advanced", 1, "What did you do yesterday?", 1, false},
		{"Advanced", 2, "What did you do yesterday?", 2, false},
		{"Advanced", 3, "What did you do yesterday?", 1, false},
	}

	for _, c := range cases {
		suggestions := GenerateFallbackSuggestions(c.level, c.stage, c.question, "daily life")
		if len(suggestions) < c.expectedCount {
			t.Errorf("Level %s Stage %d expected at least %d suggestions, got %d", c.level, c.stage, c.expectedCount, len(suggestions))
		}
		if c.hasID && suggestions[0].TranslationID == "" {
			t.Errorf("Level %s Stage %d expected Indonesian translation, got empty", c.level, c.stage)
		}
		if !c.hasID && c.level == "Advanced" && suggestions[0].TranslationID != "" {
			t.Errorf("Advanced level should not have Indonesian translation by default")
		}
	}
}

func TestFetchHelpSuggestionsFallbackWhenNoAPIKey(t *testing.T) {
	req := SuggestHelpRequest{
		Level:    "Intermediate",
		Stage:    2,
		Question: "What is your favorite hobby?",
		Topic:    "hobbies",
		History: []ChatMessageTurn{
			{Role: "user", Text: "Hello"},
			{Role: "kai", Text: "What is your favorite hobby?"},
		},
	}
	resp := FetchHelpSuggestions(nil, "", "gemini-2.5-flash", req)
	if resp.Stage != 2 {
		t.Errorf("Expected stage 2, got %d", resp.Stage)
	}
	if len(resp.Suggestions) == 0 {
		t.Fatalf("Expected suggestions, got none")
	}
	if resp.Suggestions[0].TranslationID == "" {
		t.Errorf("Expected translation_id for Intermediate fallback, got empty")
	}
}
