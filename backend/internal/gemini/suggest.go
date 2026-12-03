package gemini

import (
	"strings"
)

type SuggestionItem struct {
	Text string `json:"text"`
}

// GenerateFallbackSuggestions provides instantaneous, high quality fallback suggestions
// tailored to the level and staged scaffolding requirements.
func GenerateFallbackSuggestions(level string, stage int, question, topic string) []SuggestionItem {
	lvl := strings.ToLower(strings.TrimSpace(level))
	if lvl == "" {
		lvl = "intermediate"
	}

	qClean := strings.TrimSpace(question)
	if qClean == "" {
		qClean = "What are your thoughts?"
	}

	switch lvl {
	case "beginner":
		switch stage {
		case 1:
			return []SuggestionItem{
				{
					Text: "Tell your tutor a simple fact about yourself or your day.",
				},
			}
		case 2:
			return []SuggestionItem{
				{
					Text: "I usually...",
				},
				{
					Text: "Yesterday, I...",
				},
			}
		default: // Stage 3: full sentences
			return []SuggestionItem{
				{
					Text: "I usually prefer mornings because it is quiet.",
				},
				{
					Text: "I am a night owl because I focus better late.",
				},
			}
		}

	case "advanced":
		switch stage {
		case 1:
			return []SuggestionItem{
				{
					Text: "Consider evaluating the trade-offs or contrasting perspectives.",
				},
			}
		case 2:
			return []SuggestionItem{
				{
					Text: "Although there are valid points on both sides...",
				},
				{
					Text: "From my perspective, the underlying issue revolves around...",
				},
			}
		default: // Stage 3: challenge / advanced argument
			return []SuggestionItem{
				{
					Text: "Challenge: Try using 'Although' or 'On the other hand' to express nuanced view.",
				},
			}
		}

	default: // Intermediate
		switch stage {
		case 1:
			return []SuggestionItem{
				{
					Text: "Tutor asked: " + qClean,
				},
			}
		case 2:
			return []SuggestionItem{
				{
					Text: "I usually tend to...",
				},
				{
					Text: "To be honest, I think...",
				},
				{
					Text: "In my experience...",
				},
			}
		default: // Stage 3: full example sentence
			return []SuggestionItem{
				{
					Text: "I'd definitely say I'm more of a morning person these days.",
				},
				{
					Text: "It really depends on my work schedule throughout the week.",
				},
			}
		}
	}
}
