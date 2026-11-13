package gemini

// Deterministic validation of the enhancement payload.
//
// The prompt asks the model for well-formed alternatives. The prompt is not
// the guarantee. Measured on the earlier v2 run, 2 of 17 register-mismatch
// cases came back with register.match=false and no alternative at all -- the
// model detected the mismatch and then offered nothing to do about it, which
// is the worst of both worlds: it tells the learner something is off and
// leaves them without a way to fix it.
//
// So the payload is checked against explicit rules, and a violation triggers
// ONE targeted repair with the rule quoted back. If the repair also fails, the
// enhancement degrades to nothing (the correction is already on screen) and
// the failure is logged with the rule name.
//
// These rules are deliberately simple and checkable. A validator that needs
// its own test corpus is not a validator, it is another model.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// EnhancementRule names a violated rule. The string is logged, so it is part
// of the observable contract; keep it stable.
type EnhancementRule string

const (
	// RuleMismatchNeedsAlternative: register.match=false means the learner's
	// wording does not fit the situation. Saying so without offering at least
	// one concrete alternative is not actionable.
	RuleMismatchNeedsAlternative EnhancementRule = "mismatch_needs_alternative"
	// RuleStiffNeedsAlternative: a clean sentence scored low on naturalness
	// needs a suggestion, or the score is noise.
	RuleStiffNeedsAlternative EnhancementRule = "stiff_needs_alternative"
	// RuleAlternativeIncomplete: an alternative must carry the fields that
	// make it usable: register, text, when_to_use and why_better.
	RuleAlternativeIncomplete EnhancementRule = "alternative_incomplete"
	// RuleTooManyAlternatives: more than two rewrites is cognitive overload
	// and usually means the model is padding.
	RuleTooManyAlternatives EnhancementRule = "too_many_alternatives"
	// RuleAlternativeIsOriginal: an "alternative" identical to the learner's
	// own sentence teaches nothing.
	RuleAlternativeIsOriginal EnhancementRule = "alternative_is_original"
	// RuleAlternativesRepeat: two alternatives in the same register are one
	// alternative written twice.
	RuleAlternativesRepeat EnhancementRule = "alternatives_repeat"
	// RuleRegisterMatchInconsistent: detected register != expected register must not claim match=true.
	RuleRegisterMatchInconsistent EnhancementRule = "register_match_inconsistent"
	// RuleTranslationRequired: Beginner/Intermediate alternatives must carry an
	// Indonesian translation_id. The app renders it under the alternative; a
	// blank id means the learner sees English they cannot fully use yet.
	RuleTranslationRequired EnhancementRule = "translation_required"
	// RuleAlternativeNewEntity: an alternative must not introduce facts the
	// learner did not say. A "rewrite" that adds a name, place, or number is a
	// different sentence, and the user cannot tell where it came from.
	RuleAlternativeNewEntity EnhancementRule = "alternative_new_entity"
	// RuleAlternativeTooLong: an alternative is a rewrite, not an expansion.
	// Beyond ~1.5x the original it stops being the learner's own sentence.
	RuleAlternativeTooLong EnhancementRule = "alternative_too_long"
)

// MaxEnhancementAlternatives is the volume cap. The prompt asks for at most 2;
// the validator enforces it.
const MaxEnhancementAlternatives = 2

// EnhancementViolation is one failed rule, with the repair instruction that
// quotes it. The instruction is short on purpose: a long general re-prompt
// makes the model redo everything and usually re-breaks something else.
type EnhancementViolation struct {
	Rule        EnhancementRule
	Instruction string
}

func (v EnhancementViolation) String() string {
	return string(v.Rule)
}

// ValidateEnhancement checks one parsed payload against the rules.
//
// `original` is the learner's own sentence, used to detect an "alternative"
// that is just the original. `correctionStatus` is the layer-1 verdict, which
// decides whether RuleStiffNeedsAlternative applies (a corrected sentence is
// already being rewritten by the correction, so a low naturalness score there
// is not a separate obligation).
//
// Returns nil when the payload is acceptable.
func ValidateEnhancement(e *Enhancement, original, correctionStatus string, scenarioAndFormality ...string) *EnhancementViolation {
	return ValidateEnhancementWithLevel(e, original, correctionStatus, "", scenarioAndFormality...)
}

// ValidateEnhancementWithLevel is ValidateEnhancement plus the learner level,
// which decides whether every alternative must carry an Indonesian
// translation_id. Keep ValidateEnhancement for callers that have no level.
func ValidateEnhancementWithLevel(e *Enhancement, original, correctionStatus, level string, scenarioAndFormality ...string) *EnhancementViolation {
	if e == nil {
		return nil
	}

	var scenario, formality string
	if len(scenarioAndFormality) > 0 {
		scenario = scenarioAndFormality[0]
	}
	if len(scenarioAndFormality) > 1 {
		formality = scenarioAndFormality[1]
	}

	// Volume first: if the list is too long, nothing else about it matters.
	if len(e.Alternatives) > MaxEnhancementAlternatives {
		return &EnhancementViolation{
			Rule: RuleTooManyAlternatives,
			Instruction: fmt.Sprintf(
				"Return at most %d alternatives, not %d. Keep the two most useful, "+
					"in different registers.", MaxEnhancementAlternatives, len(e.Alternatives)),
		}
	}

	// Every alternative must be complete and must differ from the original.
	seenRegister := map[string]bool{}
	normOriginal := normalizeForCompare(original)
	for i, a := range e.Alternatives {
		if strings.TrimSpace(a.Register) == "" || strings.TrimSpace(a.Text) == "" ||
			strings.TrimSpace(a.WhenToUse) == "" || strings.TrimSpace(a.WhyBetter) == "" {
			return &EnhancementViolation{
				Rule: RuleAlternativeIncomplete,
				Instruction: "Every alternative needs all four fields: register, text, " +
					"when_to_use, why_better. Fill the missing ones; do not add new alternatives.",
			}
		}
		if normOriginal != "" && normalizeForCompare(a.Text) == normOriginal {
			return &EnhancementViolation{
				Rule: RuleAlternativeIsOriginal,
				Instruction: fmt.Sprintf(
					"Alternative %d is identical to the learner's own sentence. Replace it with a "+
						"genuinely different wording, or drop it.", i+1),
			}
		}
		reg := strings.ToLower(strings.TrimSpace(a.Register))
		if seenRegister[reg] {
			return &EnhancementViolation{
				Rule: RuleAlternativesRepeat,
				Instruction: fmt.Sprintf(
					"Two alternatives share the register %q. Give each a different register "+
						"(casual, neutral, polite, formal) or return only one.", reg),
			}
		}
		seenRegister[reg] = true

		// A rewrite must stay the learner's own sentence: no invented facts,
		// no expansion into a paragraph.
		if added := newEntities(a.Text, original); len(added) > 0 {
			return &EnhancementViolation{
				Rule: RuleAlternativeNewEntity,
				Instruction: fmt.Sprintf(
					"Alternative %d introduces %s, which the learner never said. Rewrite their "+
						"OWN sentence; do not add new names, places, or numbers.", i+1,
					strings.Join(quoteAll(added), ", ")),
			}
		}
		if tooLong(a.Text, original) {
			return &EnhancementViolation{
				Rule: RuleAlternativeTooLong,
				Instruction: fmt.Sprintf(
					"Alternative %d is %d words for a %d-word original. Keep it within %.1fx "+
						"the original: rewrite, do not expand.", i+1, wordCount(a.Text),
					wordCount(original), MaxAlternativeLengthRatio),
			}
		}
	}

	det := CanonicalRegister(e.DetectedRegister)
	exp := CanonicalRegister(e.ExpectedRegister)

	// Internal consistency / H412 rule:
	// If a scenario or formality context is present:
	// A detected register that is NOT acceptable in this context must not claim match=true.
	if scenario != "" || formality != "" {
		if det != "" && !IsRegisterAcceptable(det, scenario, formality) && e.RegisterMatch {
			return &EnhancementViolation{
				Rule: RuleRegisterMatchInconsistent,
				Instruction: fmt.Sprintf(
					"Detected register %q is not acceptable for %q. Set register.match=false "+
						"and offer an alternative.", det, scenario),
			}
		}
	} else if det != "" && exp != "" && det != exp && e.RegisterMatch {
		return &EnhancementViolation{
			Rule: RuleRegisterMatchInconsistent,
			Instruction: fmt.Sprintf(
				"Detected register %q does not match expected register %q. Set register.match=false "+
					"and offer an alternative, or set expected to %q.", det, exp, det),
		}
	}

	// Beginner/Intermediate alternatives must be usable without knowing the
	// English wording: translation_id is what the panel shows beneath them.
	if translationRequired(level) {
		for i, a := range e.Alternatives {
			if strings.TrimSpace(a.TranslationID) == "" {
				return &EnhancementViolation{
					Rule: RuleTranslationRequired,
					Instruction: fmt.Sprintf(
						"Alternative %d is missing translation_id. Add the accurate Indonesian "+
							"translation of that alternative; do not change its English text.", i+1),
				}
			}
		}
	}

	// A detected mismatch must come with something to say instead.
	if !e.RegisterMatch && len(e.Alternatives) == 0 {
		expected := strings.TrimSpace(e.ExpectedRegister)
		if expected == "" {
			expected = "the situation"
		}
		return &EnhancementViolation{
			Rule: RuleMismatchNeedsAlternative,
			Instruction: fmt.Sprintf(
				"You set register.match=false (expected %s) but returned no alternatives. "+
					"Give at least one alternative in the %s register.", expected, expected),
		}
	}

	// A clean sentence scored as stiff needs a concrete suggestion, or the
	// score is an assertion with nothing behind it.
	if correctionStatus == "correct" && len(e.Alternatives) == 0 && e.NaturalnessScore > 0 && e.NaturalnessScore <= 3 {
		return &EnhancementViolation{
			Rule: RuleStiffNeedsAlternative,
			Instruction: fmt.Sprintf(
				"You scored naturalness %.0f/5 but returned no alternatives. Either give at "+
					"least one more natural rewrite, or raise the score to 4 or 5 if the "+
					"sentence is in fact natural.", e.NaturalnessScore),
		}
	}

	return nil
}

// normalizeForCompare lowercases, collapses whitespace and strips terminal
// punctuation, so "Give me the menu." and "give me the menu" compare equal.
func normalizeForCompare(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimRight(s, ".!?,;:")
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' {
			if !lastSpace {
				b.WriteRune(' ')
			}
			lastSpace = true
			continue
		}
		lastSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

// RepairInstruction is the full repair prompt for one violation.
//
// It is intentionally narrow: it names the violated rule, quotes it, and asks
// for a corrected payload only. It does not re-send the whole analysis task,
// because a model asked to redo everything usually returns a different answer
// to questions that were already fine.
func RepairInstruction(v *EnhancementViolation) string {
	return "Your previous report_enhancement call broke a rule: " + string(v.Rule) + ".\n" +
		v.Instruction + "\n" +
		"Call report_enhancement again with the same naturalness and register " +
		"assessment, and only fix what the rule names."
}

// translationRequired reports whether a level expects Indonesian translations.
// Unknown/empty level is treated as not requiring them: the validator must not
// reject payloads for context it was never given.
func translationRequired(level string) bool {
	return strings.EqualFold(strings.TrimSpace(level), "Beginner") ||
		strings.EqualFold(strings.TrimSpace(level), "Intermediate")
}

// MaxAlternativeLengthRatio bounds a rewrite against the learner's sentence.
// Fragments are exempt: completing "mornings" into a full sentence is the
// point of scaffolding, not an expansion.
const MaxAlternativeLengthRatio = 1.5

// minWordsForLengthCheck is the fragment threshold. Below it the original is
// too short for a ratio to mean anything.
const minWordsForLengthCheck = 4

func wordCount(s string) int {
	return len(strings.Fields(s))
}

func tooLong(alternative, original string) bool {
	orig := wordCount(original)
	if orig < minWordsForLengthCheck {
		return false
	}
	return float64(wordCount(alternative)) > MaxAlternativeLengthRatio*float64(orig)
}

// newEntities returns numbers and mid-sentence capitalised words that appear
// in the alternative but nowhere in the original. Sentence-initial capitals
// are ordinary grammar, and a word the learner already used is not new, so
// neither counts.
func newEntities(alternative, original string) []string {
	known := map[string]bool{}
	for _, w := range wordTokens(original) {
		known[w] = true
	}
	for _, n := range numberTokens(original) {
		known[n] = true
	}

	var added []string
	// Compare numbers by value, so "twenty" for "20" is the same fact while
	// "three" for "two" is a new one. Map iteration order is not stable, so
	// sort for a deterministic repair message.
	origNumbers := numberValues(original)
	var newNumbers []string
	for v := range numberValues(alternative) {
		if !origNumbers[v] {
			newNumbers = append(newNumbers, v)
		}
	}
	sort.Strings(newNumbers)
	added = append(added, newNumbers...)
	words := strings.Fields(alternative)
	for i, w := range words {
		// Sentence-initial capitals are grammar, not a claim about the world.
		if i == 0 || strings.ContainsAny(words[i-1][len(words[i-1])-1:], ".!?") {
			continue
		}
		clean := strings.Trim(w, ".,!?;:\"'“”‘’")
		r := []rune(clean)
		if len(r) == 0 || r[0] < 'A' || r[0] > 'Z' {
			continue
		}
		lower := strings.ToLower(clean)
		if lower == "i" || known[lower] {
			continue
		}
		added = append(added, clean)
	}
	return added
}

// numberValues maps every numeric expression in s to a canonical value, so
// digits and spelled-out words compare by meaning rather than spelling.
func numberValues(s string) map[string]bool {
	vals := map[string]bool{}
	for _, tok := range numberTokens(s) {
		vals[canonicalNumber(tok)] = true
	}
	for _, w := range wordTokens(s) {
		if v, ok := numberWordValue[w]; ok {
			vals[strconv.Itoa(v)] = true
		}
	}
	return vals
}

func canonicalNumber(tok string) string {
	if n, err := strconv.Atoi(tok); err == nil {
		return strconv.Itoa(n)
	}
	return tok
}

// numberWordValue covers the numbers that appear in learner sentences, not a
// general English parser.
var numberWordValue = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6,
	"seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11,
	"twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15,
	"sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19,
	"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60,
	"seventy": 70, "eighty": 80, "ninety": 90, "hundred": 100,
	"thousand": 1000, "million": 1000000, "dozen": 12,
}

func numberTokens(s string) []string {
	var out []string
	cur := strings.Builder{}
	flush := func() {
		if cur.Len() > 0 {
			tok := strings.TrimRight(cur.String(), ".")
			if tok != "" {
				out = append(out, tok)
			}
			cur.Reset()
		}
	}
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' {
			cur.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

func quoteAll(items []string) []string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = fmt.Sprintf("%q", s)
	}
	return out
}
