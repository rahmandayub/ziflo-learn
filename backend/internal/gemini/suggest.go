package gemini

import (
	"strings"
)

type SuggestionItem struct {
	Text          string `json:"text"`
	TranslationID string `json:"translation_id,omitempty"`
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
					Text:          "Tell Kai a simple fact about yourself or your day.",
					TranslationID: "Ceritakan pada Kai satu hal sederhana tentang dirimu atau harimu.",
				},
			}
		case 2:
			return []SuggestionItem{
				{
					Text:          "I usually...",
					TranslationID: "Saya biasanya...",
				},
				{
					Text:          "Yesterday, I...",
					TranslationID: "Kemarin, saya...",
				},
			}
		default: // Stage 3: full sentences
			return []SuggestionItem{
				{
					Text:          "I usually prefer mornings because it is quiet.",
					TranslationID: "Saya biasanya lebih suka pagi karena tenang.",
				},
				{
					Text:          "I am a night owl because I focus better late.",
					TranslationID: "Saya orang malam karena lebih fokus larut malam.",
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
					Text:          "Kai asked: " + qClean,
					TranslationID: "Kai bertanya: " + qClean,
				},
			}
		case 2:
			return []SuggestionItem{
				{
					Text:          "I usually tend to...",
					TranslationID: "Saya biasanya cenderung...",
				},
				{
					Text:          "To be honest, I think...",
					TranslationID: "Sejujurnya, menurut saya...",
				},
				{
					Text:          "In my experience...",
					TranslationID: "Dari pengalaman saya...",
				},
			}
		default: // Stage 3: full example sentence
			return []SuggestionItem{
				{
					Text:          "I'd definitely say I'm more of a morning person these days.",
					TranslationID: "Saya pasti mengatakan saya lebih suka pagi hari akhir-akhir ini.",
				},
				{
					Text:          "It really depends on my work schedule throughout the week.",
					TranslationID: "Itu sangat tergantung pada jadwal kerja saya sepanjang minggu.",
				},
			}
		}
	}
}
