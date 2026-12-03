package catalog

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	DefaultLanguage  = "English"
	DefaultAccent    = "en-US"
	DefaultVoice     = "Aoede"
	DefaultCharacter = "Maya"
)

// AccentSpec describes a regional accent option within a target language.
type AccentSpec struct {
	ID           string `json:"id"`
	LanguageID   string `json:"language_id"`
	LanguageCode string `json:"language_code"`
	Label        string `json:"label"`
	RegionTag    string `json:"region_tag"`
	PromptHint   string `json:"prompt_hint"`
}

// CharacterPreset is a curated tutor character backed by a prebuilt Gemini 4 Live voice.
type CharacterPreset struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	VoiceName       string `json:"voice_name"`
	LanguageID      string `json:"language_id"`
	AccentID        string `json:"accent_id"`
	Gender          string `json:"gender"`
	Tagline         string `json:"tagline"`
	PersonalityHint string `json:"personality_hint"`
}

// LanguageSpec defines a target language and its extensible accent/pedagogical metadata.
type LanguageSpec struct {
	ID                 string       `json:"id"`
	Code               string       `json:"code"`
	DisplayName        string       `json:"display_name"`
	Enabled            bool         `json:"enabled"`
	DefaultAccent      string       `json:"default_accent"`
	L1InterferenceHint string       `json:"l1_interference_hint,omitempty"`
	Accents            []AccentSpec `json:"accents"`
}

// CatalogResponse is the public JSON projection served by GET /api/catalog.
type CatalogResponse struct {
	Languages  []LanguageSpec    `json:"languages"`
	Characters []CharacterPreset `json:"characters"`
}

var languages = []LanguageSpec{
	{
		ID:            "English",
		Code:          "en",
		DisplayName:   "English",
		Enabled:       true,
		DefaultAccent: "en-US",
		Accents: []AccentSpec{
			{
				ID:           "en-US",
				LanguageID:   "English",
				LanguageCode: "en-US",
				Label:        "American",
				RegionTag:    "US",
				PromptHint:   "Speak naturally with a standard American English accent and conversational rhythm.",
			},
			{
				ID:           "en-GB",
				LanguageID:   "English",
				LanguageCode: "en-GB",
				Label:        "British",
				RegionTag:    "UK",
				PromptHint:   "Speak naturally with a clear, modern British English accent and phrasing.",
			},
			{
				ID:           "en-AU",
				LanguageID:   "English",
				LanguageCode: "en-AU",
				Label:        "Australian",
				RegionTag:    "AU",
				PromptHint:   "Speak naturally with a friendly Australian English accent and relaxed cadence.",
			},
			{
				ID:           "en-IN",
				LanguageID:   "English",
				LanguageCode: "en-IN",
				Label:        "Indian",
				RegionTag:    "IN",
				PromptHint:   "Speak naturally with a clear, warm Indian English accent and articulation.",
			},
		},
	},
}

var curatedCharacters = []CharacterPreset{
	{
		ID:              "maya-us",
		Name:            "Maya",
		VoiceName:       "Aoede",
		LanguageID:      "English",
		AccentID:        "en-US",
		Gender:          "female",
		Tagline:         "Warm, clear everyday American conversationalist",
		PersonalityHint: "You are Maya, a warm, encouraging American English tutor.",
	},
	{
		ID:              "claire-us",
		Name:            "Claire",
		VoiceName:       "Kore",
		LanguageID:      "English",
		AccentID:        "en-US",
		Gender:          "female",
		Tagline:         "Crisp, upbeat pacing for daily fluency",
		PersonalityHint: "You are Claire, an upbeat, supportive American English tutor.",
	},
	{
		ID:              "leo-us",
		Name:            "Leo",
		VoiceName:       "Puck",
		LanguageID:      "English",
		AccentID:        "en-US",
		Gender:          "male",
		Tagline:         "Playful, relaxed US casual conversation",
		PersonalityHint: "You are Leo, a friendly, relaxed American English tutor.",
	},
	{
		ID:              "marcus-us",
		Name:            "Marcus",
		VoiceName:       "Fenrir",
		LanguageID:      "English",
		AccentID:        "en-US",
		Gender:          "male",
		Tagline:         "Steady, confident tone for interviews & work",
		PersonalityHint: "You are Marcus, a calm, articulate American English tutor.",
	},
	{
		ID:              "oliver-uk",
		Name:            "Oliver",
		VoiceName:       "Charon",
		LanguageID:      "English",
		AccentID:        "en-GB",
		Gender:          "male",
		Tagline:         "Measured British articulation for structured practice",
		PersonalityHint: "You are Oliver, a patient, articulate British English tutor.",
	},
	{
		ID:              "ruby-uk",
		Name:            "Ruby",
		VoiceName:       "Zephyr",
		LanguageID:      "English",
		AccentID:        "en-GB",
		Gender:          "female",
		Tagline:         "Bright, natural London-leaning British English",
		PersonalityHint: "You are Ruby, a bright, encouraging British English tutor.",
	},
	{
		ID:              "liam-au",
		Name:            "Liam",
		VoiceName:       "Orus",
		LanguageID:      "English",
		AccentID:        "en-AU",
		Gender:          "male",
		Tagline:         "Easygoing Australian cadence for travel & stories",
		PersonalityHint: "You are Liam, an easygoing, encouraging Australian English tutor.",
	},
	{
		ID:              "priya-in",
		Name:            "Priya",
		VoiceName:       "Autonoe",
		LanguageID:      "English",
		AccentID:        "en-IN",
		Gender:          "female",
		Tagline:         "Clear, expressive Indian English for global teams",
		PersonalityHint: "You are Priya, a clear, supportive Indian English tutor.",
	},
}

var voiceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_/-]{1,128}$`)

// IsLanguageSupported reports whether lang is an enabled target language.
func IsLanguageSupported(lang string) bool {
	trimmed := strings.TrimSpace(lang)
	for _, l := range languages {
		if l.Enabled && strings.EqualFold(l.ID, trimmed) {
			return true
		}
	}
	return false
}

// ResolveAccent looks up an accent within lang, falling back to the language's default when empty.
func ResolveAccent(lang, accentID string) (AccentSpec, bool) {
	trimmedLang := strings.TrimSpace(lang)
	if trimmedLang == "" {
		trimmedLang = DefaultLanguage
	}
	trimmedAccent := strings.TrimSpace(accentID)
	for _, l := range languages {
		if !l.Enabled || !strings.EqualFold(l.ID, trimmedLang) {
			continue
		}
		if trimmedAccent == "" {
			trimmedAccent = l.DefaultAccent
		}
		for _, a := range l.Accents {
			if strings.EqualFold(a.ID, trimmedAccent) {
				return a, true
			}
		}
		return AccentSpec{}, false
	}
	return AccentSpec{}, false
}

// FindCharacter looks up a curated character by voiceName or character name.
func FindCharacter(lang, accentID, voiceOrName string) (CharacterPreset, bool) {
	target := strings.TrimSpace(voiceOrName)
	if target == "" {
		return CharacterPreset{}, false
	}
	for _, c := range curatedCharacters {
		if lang != "" && !strings.EqualFold(c.LanguageID, lang) {
			continue
		}
		if accentID != "" && !strings.EqualFold(c.AccentID, accentID) {
			continue
		}
		if strings.EqualFold(c.VoiceName, target) || strings.EqualFold(c.Name, target) || strings.EqualFold(c.ID, target) {
			return c, true
		}
	}
	return CharacterPreset{}, false
}

// ValidVoiceID reports whether v is a curated voice name or a safe Gemini Voices API resource ID.
func ValidVoiceID(v string) bool {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" || !voiceIDPattern.MatchString(trimmed) {
		return false
	}
	return true
}

// SanitizeCharacterName cleans and bounds a character display name, rejecting "Kai" and control chars.
func SanitizeCharacterName(name string) string {
	runes := make([]rune, 0, 40)
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '\'' || r == '.' {
			runes = append(runes, r)
			if len(runes) >= 40 {
				break
			}
		}
	}
	cleaned := strings.TrimSpace(string(runes))
	if cleaned == "" || strings.EqualFold(cleaned, "Kai") || utf8.RuneCountInString(cleaned) > 40 {
		return ""
	}
	return cleaned
}

// MigrateLegacyPersona maps legacy persona/voice pairs to curated character + accent defaults.
func MigrateLegacyPersona(persona, voice string) (character, accent string) {
	v := strings.TrimSpace(voice)
	if c, ok := FindCharacter(DefaultLanguage, "", v); ok {
		return c.Name, c.AccentID
	}
	p := SanitizeCharacterName(persona)
	if p != "" {
		return p, DefaultAccent
	}
	return DefaultCharacter, DefaultAccent
}

// PublicCatalog returns enabled languages, accents, and curated characters for the frontend.
func PublicCatalog() CatalogResponse {
	enabledLangs := make([]LanguageSpec, 0, len(languages))
	for _, l := range languages {
		if l.Enabled {
			enabledLangs = append(enabledLangs, l)
		}
	}
	chars := make([]CharacterPreset, len(curatedCharacters))
	copy(chars, curatedCharacters)
	return CatalogResponse{
		Languages:  enabledLangs,
		Characters: chars,
	}
}
