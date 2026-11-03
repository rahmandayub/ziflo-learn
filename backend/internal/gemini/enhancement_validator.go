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
