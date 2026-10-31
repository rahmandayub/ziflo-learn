package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

type SuggestionItem struct {
	Text          string `json:"text"`
	TranslationID string `json:"translation_id,omitempty"`
}

type SuggestHelpRequest struct {
	Level    string            `json:"level"`    // Beginner | Intermediate | Advanced
	Stage    int               `json:"stage"`    // 1 (nudge), 2 (starters), 3 (example sentence)
	Question string            `json:"question"` // Kai's last question
	Topic    string            `json:"topic"`
	History  []ChatMessageTurn `json:"history,omitempty"`
}

type ChatMessageTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type SuggestHelpResponse struct {
	Stage       int              `json:"stage"`
	Level       string           `json:"level"`
	Suggestions []SuggestionItem `json:"suggestions"`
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
					Text: "Kai asked: " + qClean,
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

// FetchHelpSuggestions generates structured suggestions using Gemini REST API when available,
// or falls back to GenerateFallbackSuggestions instantly.
func FetchHelpSuggestions(ctx context.Context, apiKey string, req SuggestHelpRequest) SuggestHelpResponse {
	stage := req.Stage
	if stage < 1 || stage > 3 {
		stage = 1
	}

	if apiKey == "" {
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}

	// Call small Gemini text model (e.g. gemini-2.5-flash or gemini-1.5-flash)
	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent?key=%s", apiKey)

	prompt := fmt.Sprintf(`You are helping an English language learner in a speaking conversation.
User Level: %s
Conversation Topic: %s
Kai's Last Question: "%s"
Scaffolding Stage: %d
(Stage 1 = gentle nudge / simpler restatement; Stage 2 = sentence starter(s); Stage 3 = full example sentence(s)).

Requirements:
- Level beginner: 2 short sentences, provide Indonesian translation in translation_id.
- Level intermediate: 2-3 sentence starters with different angles, translation optional.
- Level advanced: keywords, argument ideas, or challenge, no translation.

Return ONLY a JSON object with this exact structure:
{
  "stage": %d,
  "suggestions": [
    { "text": "...", "translation_id": "..." }
  ]
}`, req.Level, req.Topic, req.Question, stage, stage)

	bodyData := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"parts": []map[string]interface{}{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"responseMimeType": "application/json",
			"temperature":      0.3,
		},
	}

	jsonBytes, err := json.Marshal(bodyData)
	if err != nil {
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}
	httpReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		log.Printf("[SUGGEST HELP] Gemini request failed (%v), using fallback", err)
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		log.Printf("[SUGGEST HELP] Gemini returned status %d (%s), using fallback", resp.StatusCode, string(b))
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}

	type GeminiResponse struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}

	var geminiResp GeminiResponse
	if err := json.NewDecoder(resp.Body).Decode(&geminiResp); err != nil || len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}

	rawJSON := geminiResp.Candidates[0].Content.Parts[0].Text
	var parsed struct {
		Stage       int              `json:"stage"`
		Suggestions []SuggestionItem `json:"suggestions"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil || len(parsed.Suggestions) == 0 {
		return SuggestHelpResponse{
			Stage:       stage,
			Level:       req.Level,
			Suggestions: GenerateFallbackSuggestions(req.Level, stage, req.Question, req.Topic),
		}
	}

	return SuggestHelpResponse{
		Stage:       stage,
		Level:       req.Level,
		Suggestions: parsed.Suggestions,
	}
}

