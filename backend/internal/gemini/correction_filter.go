package gemini

import (
	"log"
	"strings"
)

// MinConfidence is the server-side threshold for keeping LLM corrections.
// Below this, corrections are dropped and logged for later tuning.
const MinConfidence = 0.6

// FilterCorrections drops low-quality corrections:
//   - likely_stt_error == true (speech mishearing, not a learner error)
//   - confidence set and below MinConfidence
//   - identical original/corrected (case-insensitive, punctuation-trimmed)
//   - duplicate-word nonsense ("cats, but cats")
//
// It returns (kept, dropped). Zero confidence means "not provided" (legacy
// payloads) and is kept.
func FilterCorrections(errors []ErrorDetail) (kept, dropped []ErrorDetail) {
	for _, e := range errors {
		orig := strings.TrimSpace(e.OriginalText())
		corr := strings.TrimSpace(e.CorrectedText())
		reason := ""
		switch {
		case e.LikelySTTError:
			reason = "likely_stt_error"
		case e.Confidence > 0 && e.Confidence < MinConfidence:
			reason = "low_confidence"
		case orig != "" && strings.EqualFold(sanitizeOriginal(orig), sanitizeOriginal(corr)):
			reason = "identical"
		case IsDuplicateWordCorrection(orig, corr):
			reason = "duplicate_word"
		case IsStutterCorrection(orig, corr):
			reason = "stutter"
		}
		if reason != "" {
			// Counts and categories only: the spans are the learner's own words.
			log.Printf("[GEMINI] Dropped correction reason=%s category=%q original_chars=%d corrected_chars=%d confidence=%.2f stt=%v",
				reason, e.Category, len(orig), len(corr), e.Confidence, e.LikelySTTError)
			dropped = append(dropped, e)
			continue
		}
		kept = append(kept, e)
	}
	return kept, dropped
}

// IsDuplicateWordCorrection reports nonsense corrections where the corrected
// text only repeats a word (e.g. "cats, but cats"). Heuristic: any content
// word (len>=3) appearing twice in a short corrected fragment.
func IsDuplicateWordCorrection(original, corrected string) bool {
	// Identical (modulo case/punct) is always a duplicate.
	if original != "" && strings.EqualFold(sanitizeOriginal(original), sanitizeOriginal(corrected)) {
		return true
	}
	tokens := strings.FieldsFunc(strings.ToLower(corrected), func(r rune) bool {
		return r < 'a' || r > 'z'
	})
	if len(tokens) == 0 {
		return false
	}
	seen := map[string]int{}
	for _, tok := range tokens {
		if len(tok) < 3 {
			continue
		}
		seen[tok]++
		if seen[tok] >= 2 {
			return true
		}
	}
	return false
}

// IsStutterCorrection reports a correction whose only effect is removing a
// word the speaker repeated ("the the" -> "the").
//
// This is a disfluency, not a grammar error. The prompt already says not to
// flag fillers and repetitions, but the model does it anyway: measured on the
// hard corpus, "Um I would like to uhm ask about the the refund policy please."
// came back as a correction of "the the" -> "the". That was the only false
// positive in the 51-item adversarial set.
//
// The duplicate-word filter above does not catch it, because that filter looks
// for a word repeated in the *corrected* text. Here the repetition is in the
// original and the correction removes it.
func IsStutterCorrection(original, corrected string) bool {
	origTokens := wordTokens(original)
	corrTokens := wordTokens(corrected)
	if len(origTokens) == 0 || len(corrTokens) == 0 {
		return false
	}
	// Removing one occurrence of an adjacent repeated word is the only shape
	// this rule allows. Anything else is a real edit.
	if len(origTokens) != len(corrTokens)+1 {
		return false
	}
	// The repeated pair must be adjacent and identical.
	repeated := ""
	for i := 1; i < len(origTokens); i++ {
		if origTokens[i] == origTokens[i-1] {
			repeated = origTokens[i]
			break
		}
	}
	if repeated == "" {
		return false
	}
	// Dropping exactly one copy of that word must reproduce the correction.
	for i := 0; i < len(origTokens); i++ {
		if origTokens[i] != repeated {
			continue
		}
		without := make([]string, 0, len(origTokens)-1)
		without = append(without, origTokens[:i]...)
		without = append(without, origTokens[i+1:]...)
		if equalTokens(without, corrTokens) {
			return true
		}
	}
	return false
}

// wordTokens lowercases and splits on non-letters, so punctuation and casing
// cannot hide a stutter.
func wordTokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r < 'a' || r > 'z'
	})
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
