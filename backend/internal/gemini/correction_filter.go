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
