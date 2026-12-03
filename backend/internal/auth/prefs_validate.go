package auth

import (
	"errors"
	"unicode"
	"unicode/utf8"

	"ziflo/backend/internal/catalog"
)

// ErrInvalidPreferences reports a preference value outside the server
// allowlists. Handlers map it to 400 validation_failed.
var ErrInvalidPreferences = errors.New("auth: invalid preferences")

// maxLanguageRunes bounds target_language before it can reach the Gemini
// system prompt (token-bloat guard). The allowlist check below is the
// injection guard; this cap keeps even a listed label short.
const maxLanguageRunes = 40

// validLanguageChars mirrors session.normalizeLang: letters, space, hyphen,
// apostrophe only — no newlines or control characters that could start a new
// prompt line.
func validLanguageChars(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || r == ' ' || r == '-' || r == '\'' {
			continue
		}
		return false
	}
	return true
}

// ValidatePreferences rejects any preference outside the server's allowlists
// (the session.go buckets, not the FE's config constants). target_language
// must be in session.SupportedLanguages and length/charset-bounded so it is
// safe to interpolate into the Gemini system prompt.
func ValidatePreferences(p Preferences) error {
	if utf8.RuneCountInString(p.TargetLanguage) == 0 ||
		utf8.RuneCountInString(p.TargetLanguage) > maxLanguageRunes ||
		!validLanguageChars(p.TargetLanguage) {
		return ErrInvalidPreferences
	}
	if !catalog.IsLanguageSupported(p.TargetLanguage) {
		return ErrInvalidPreferences
	}
	switch p.Level {
	case "Beginner", "Intermediate", "Advanced":
	default:
		return ErrInvalidPreferences
	}
	if _, ok := catalog.ResolveAccent(p.TargetLanguage, p.Accent); !ok {
		return ErrInvalidPreferences
	}
	if !catalog.ValidVoiceID(p.Voice) {
		return ErrInvalidPreferences
	}
	if catalog.SanitizeCharacterName(p.Character) == "" {
		return ErrInvalidPreferences
	}
	return nil
}
