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
	}{
		{"Beginner", 1, "What did you do yesterday?", 1},
		{"Beginner", 2, "What did you do yesterday?", 2},
		{"Beginner", 3, "What did you do yesterday?", 2},
		{"Intermediate", 1, "What did you do yesterday?", 1},
		{"Intermediate", 2, "What did you do yesterday?", 3},
		{"Intermediate", 3, "What did you do yesterday?", 2},
		{"Advanced", 1, "What did you do yesterday?", 1},
		{"Advanced", 2, "What did you do yesterday?", 2},
		{"Advanced", 3, "What did you do yesterday?", 1},
	}

	for _, c := range cases {
		suggestions := GenerateFallbackSuggestions(c.level, c.stage, c.question, "daily life")
		if len(suggestions) < c.expectedCount {
			t.Errorf("Level %s Stage %d expected at least %d suggestions, got %d", c.level, c.stage, c.expectedCount, len(suggestions))
		}
	}
}
