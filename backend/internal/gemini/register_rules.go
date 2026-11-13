package gemini

import "strings"

// CanonicalRegister returns the normalized lower-case register name.
func CanonicalRegister(reg string) string {
	return strings.ToLower(strings.TrimSpace(reg))
}

// AcceptableRegisters returns the set of registers considered pragmatically acceptable
// for a given conversation scenario and formality level.
//
// Sociolinguistic justifications:
//
//  1. Casual / friend ("casual chat with a friend", formality: "casual"):
//     Between social equals with minimal social distance, informal phrasing ("casual"),
//     unmarked standard English ("neutral"), and direct bald-on-record imperatives
//     ("blunt", e.g. "Sit down", "Give me the menu") are pragmatically natural and
//     non-face-threatening (Brown & Levinson 1987). Acceptable: casual, neutral, blunt.
//
//  2. Team meeting / colleagues ("meeting with a team", formality: "neutral"):
//     Peers collaborating on equal footing routinely use standard declarative English
//     ("neutral"), friendly conversation ("casual"), and courteous phrasing ("polite").
//     Blunt commands are inappropriate in collaborative teamwork.
//     Acceptable: neutral, casual, polite.
//
//  3. Service / hospitality ("ordering at a restaurant"):
//     In cafe and dining settings, polite requests ("polite"), standard ordering
//     ("neutral", e.g. "Can I have a coffee?"), and relaxed cafe idiom ("casual",
//     e.g. "the big one") are common and idiomatic. Blunt imperatives ("Give me the menu")
//     are rude to service staff.
//     Acceptable: polite, neutral, casual.
//
//  4. Customer service & strangers ("customer service call", "asking a stranger for directions"):
//     Conversing with service agents or strangers in public requires baseline courtesy.
//     Acceptable: polite, neutral.
//
//  5. Professional / upward ("job interview", "email to a boss", formality: "formal"):
//     Evaluative interviews and upward workplace communication carry hierarchical
//     distance; blunt directives ("Sit down", "I want you to send me the report") and
//     casual slang are unacceptable.
//     Acceptable: formal, polite.
func containsWord(haystack, word string) bool {
	// Word-boundary match: "bossa nova" must not match "boss",
	// "friendly" must not match "friend", "informal" must not match "formal".
	// Tokenise on non-letters; phrase callers check multi-word phrases first.
	words := strings.FieldsFunc(haystack, func(r rune) bool {
		return r < 'a' || r > 'z'
	})
	for _, w := range words {
		if w == word {
			return true
		}
	}
	return false
}

func AcceptableRegisters(scenario, formality string) map[string]bool {
	sc := strings.ToLower(strings.TrimSpace(scenario))
	fm := strings.ToLower(strings.TrimSpace(formality))

	// Direct scenario match first. Phrases before single words so
	// "friendly customer service" hits customer-service, not friend.
	// All single-word checks use word boundaries to avoid substring
	// collisions on free-text topics (bossa nova, informal, friendly).
	switch {
	case strings.Contains(sc, "customer service"):
		return map[string]bool{"polite": true, "neutral": true}
	case strings.Contains(sc, "casual chat"):
		return map[string]bool{"casual": true, "neutral": true, "polite": true, "blunt": true}
	case containsWord(sc, "friend"):
		return map[string]bool{"casual": true, "neutral": true, "polite": true, "blunt": true}
	case containsWord(sc, "restaurant") || containsWord(sc, "cafe") || containsWord(sc, "ordering"):
		return map[string]bool{"polite": true, "neutral": true, "casual": true}
	case containsWord(sc, "stranger") || containsWord(sc, "directions"):
		return map[string]bool{"polite": true, "neutral": true}
	case containsWord(sc, "meeting") || containsWord(sc, "team") || containsWord(sc, "colleague"):
		return map[string]bool{"neutral": true, "casual": true, "polite": true}
	case containsWord(sc, "boss") || containsWord(sc, "interview") || containsWord(sc, "formal"):
		return map[string]bool{"formal": true, "polite": true}
	}

	// Formality fallback
	switch fm {
	case "casual":
		return map[string]bool{"casual": true, "neutral": true, "polite": true, "blunt": true}
	case "formal":
		return map[string]bool{"formal": true, "polite": true}
	case "polite":
		return map[string]bool{"polite": true, "neutral": true, "casual": true}
	case "neutral":
		return map[string]bool{"neutral": true, "casual": true, "polite": true}
	default:
		// Unknown scenario and unknown formality: permissive fallback.
		// Arbitrary user topics must never suffer forced rewrites or spurious repairs.
		return map[string]bool{"casual": true, "neutral": true, "polite": true, "formal": true, "blunt": true}
	}
}

// IsFallbackScenario reports whether scenario+formality resolve to the
// permissive fallback (no bucket matched). Production topics are free-text;
// this lets sessions count how often real usage hits the fallback.
func IsFallbackScenario(scenario, formality string) bool {
	sc := strings.ToLower(strings.TrimSpace(scenario))
	fm := strings.ToLower(strings.TrimSpace(formality))
	// Mirror AcceptableRegisters bucket checks without building the map.
	if strings.Contains(sc, "customer service") {
		return false
	}
	if strings.Contains(sc, "casual chat") {
		return false
	}
	if containsWord(sc, "friend") {
		return false
	}
	if containsWord(sc, "restaurant") || containsWord(sc, "cafe") || containsWord(sc, "ordering") {
		return false
	}
	if containsWord(sc, "stranger") || containsWord(sc, "directions") {
		return false
	}
	if containsWord(sc, "meeting") || containsWord(sc, "team") || containsWord(sc, "colleague") {
		return false
	}
	if containsWord(sc, "boss") || containsWord(sc, "interview") || containsWord(sc, "formal") {
		return false
	}
	switch fm {
	case "casual", "formal", "polite", "neutral":
		return false
	default:
		return true
	}
}

// IsRegisterAcceptable checks if detected is within the acceptable register set.
func IsRegisterAcceptable(detected, scenario, formality string) bool {
	d := CanonicalRegister(detected)
	if d == "" {
		return true // don't flag empty/missing detected register as mismatch
	}
	acceptable := AcceptableRegisters(scenario, formality)
	return acceptable[d]
}

// DefaultFormality returns the canonical formality implied by a scenario when
// the client has not sent one. The app supplies level and free-text topic only;
// deriving formality here keeps the prompt and the register bucket reading the
// same signal instead of guessing separately.
//
// Returns "" for free-text topics that match no bucket: that is exactly the
// case IsFallbackScenario reports, and inventing a formality would hide it.
func DefaultFormality(scenario string) string {
	sc := strings.ToLower(strings.TrimSpace(scenario))
	switch {
	case strings.Contains(sc, "customer service"):
		return "polite"
	case strings.Contains(sc, "casual chat"):
		return "casual"
	case containsWord(sc, "friend"):
		return "casual"
	case containsWord(sc, "restaurant") || containsWord(sc, "cafe") || containsWord(sc, "ordering"):
		return "polite"
	case containsWord(sc, "stranger") || containsWord(sc, "directions"):
		return "polite"
	case containsWord(sc, "meeting") || containsWord(sc, "team") || containsWord(sc, "colleague"):
		return "neutral"
	case containsWord(sc, "boss") || containsWord(sc, "interview") || containsWord(sc, "formal"):
		return "formal"
	}
	return ""
}
