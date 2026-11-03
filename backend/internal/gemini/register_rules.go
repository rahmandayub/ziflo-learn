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
// 1. Casual / friend ("casual chat with a friend", formality: "casual"):
//    Between social equals with minimal social distance, informal phrasing ("casual"),
//    unmarked standard English ("neutral"), and direct bald-on-record imperatives
//    ("blunt", e.g. "Sit down", "Give me the menu") are pragmatically natural and
//    non-face-threatening (Brown & Levinson 1987). Acceptable: casual, neutral, blunt.
//
// 2. Team meeting / colleagues ("meeting with a team", formality: "neutral"):
//    Peers collaborating on equal footing routinely use standard declarative English
//    ("neutral"), friendly conversation ("casual"), and courteous phrasing ("polite").
//    Blunt commands are inappropriate in collaborative teamwork.
//    Acceptable: neutral, casual, polite.
//
// 3. Service / hospitality ("ordering at a restaurant"):
//    In cafe and dining settings, polite requests ("polite"), standard ordering
//    ("neutral", e.g. "Can I have a coffee?"), and relaxed cafe idiom ("casual",
//    e.g. "the big one") are common and idiomatic. Blunt imperatives ("Give me the menu")
//    are rude to service staff.
//    Acceptable: polite, neutral, casual.
//
// 4. Customer service & strangers ("customer service call", "asking a stranger for directions"):
//    Conversing with service agents or strangers in public requires baseline courtesy.
//    Acceptable: polite, neutral.
//
// 5. Professional / upward ("job interview", "email to a boss", formality: "formal"):
//    Evaluative interviews and upward workplace communication carry hierarchical
//    distance; blunt directives ("Sit down", "I want you to send me the report") and
//    casual slang are unacceptable.
//    Acceptable: formal, polite.
func AcceptableRegisters(scenario, formality string) map[string]bool {
	sc := strings.ToLower(strings.TrimSpace(scenario))
	fm := strings.ToLower(strings.TrimSpace(formality))

	// Direct scenario match first
	switch {
	case strings.Contains(sc, "friend") || strings.Contains(sc, "casual chat"):
		return map[string]bool{"casual": true, "neutral": true, "polite": true, "blunt": true}
	case strings.Contains(sc, "restaurant") || strings.Contains(sc, "cafe") || strings.Contains(sc, "ordering"):
		return map[string]bool{"polite": true, "neutral": true, "casual": true}
	case strings.Contains(sc, "customer service") || strings.Contains(sc, "stranger") || strings.Contains(sc, "directions"):
		return map[string]bool{"polite": true, "neutral": true}
	case strings.Contains(sc, "meeting") || strings.Contains(sc, "team") || strings.Contains(sc, "colleague"):
		return map[string]bool{"neutral": true, "casual": true, "polite": true}
	case strings.Contains(sc, "boss") || strings.Contains(sc, "interview") || strings.Contains(sc, "formal"):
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

// IsRegisterAcceptable checks if detected is within the acceptable register set.
func IsRegisterAcceptable(detected, scenario, formality string) bool {
	d := CanonicalRegister(detected)
	if d == "" {
		return true // don't flag empty/missing detected register as mismatch
	}
	acceptable := AcceptableRegisters(scenario, formality)
	return acceptable[d]
}

