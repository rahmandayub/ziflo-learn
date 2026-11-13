package gemini

// Non-blocking enhancement layer (feedback profile v2).
//
// Why this is a second call rather than extra fields on the correction call:
//
//  1. The Live API delivers functionCall.args as ONE complete JSON object.
//     There is no partial/delta form, so correction fields cannot be parsed
//     "first" out of a single call. Incremental delivery is not available.
//  2. Sharing the call makes the correction pay for the enhancement. Measured
//     on the production payload: a correction-only call runs 842 ms median,
//     the v2 monolith 2,700 ms. The learner waited 3.2x longer for a verdict
//     that could have been ready in under a second.
//
// So the correction keeps the fast, small schema, and the enhancement runs
// afterwards against its own small prompt. The correction is delivered the
// moment it is ready; the enhancement follows as a second event.
//
// Everything here is inert unless ZIFLO_FEEDBACK_PROFILE=v2. The default v1
// path does not call this code at all.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// EnhancementTrigger decides whether the enhancement pass runs for a turn.
//
// Running it on every turn costs a second call per turn for feedback that is
// often "nothing to improve". The default runs it only when it can produce
// something the learner can act on: a register mismatch, or a sentence that is
// grammatical but stiff. A turn that was corrected already has the learner's
// attention on the error; stacking a rewrite on top is noise.
type EnhancementTrigger string

const (
	// EnhancementAlways runs on every turn. Most expensive, most complete.
	EnhancementAlways EnhancementTrigger = "always"
	// EnhancementCorrectedOrCorrect runs when the sentence is correct or corrected.
	EnhancementCorrectedOrCorrect EnhancementTrigger = "corrected-or-correct"
	// EnhancementMismatch runs when the sentence is correct (so the learner
	// gets nothing otherwise) or when a register mismatch is plausible.
	// This is the default: it is the cheapest policy that still covers the
	// case the enhancement layer exists for.
	EnhancementMismatch EnhancementTrigger = "mismatch"
	// EnhancementRegisterEligible runs for correct turns and for
	// not_applicable full utterances (excluding fillers/backchannels).
	// not_applicable fragments ("mornings", "yes please", "What?") never
	// dispatch even under this policy.
	EnhancementRegisterEligible EnhancementTrigger = "register-eligible"
	// EnhancementOff disables layer 2 entirely while keeping the v2 flag on.
	EnhancementOff EnhancementTrigger = "off"
)

// DefaultEnhancementTrigger is the shipped policy.
const DefaultEnhancementTrigger = EnhancementMismatch

// ParseEnhancementTrigger maps an env value to a trigger, defaulting safely.
func ParseEnhancementTrigger(s string) EnhancementTrigger {
	switch EnhancementTrigger(strings.ToLower(strings.TrimSpace(s))) {
	case EnhancementAlways:
		return EnhancementAlways
	case EnhancementCorrectedOrCorrect:
		return EnhancementCorrectedOrCorrect
	case EnhancementRegisterEligible:
		return EnhancementRegisterEligible
	case EnhancementOff:
		return EnhancementOff
	case EnhancementMismatch:
		return EnhancementMismatch
	default:
		return DefaultEnhancementTrigger
	}
}

// IsFullUtterance reports whether text is a full utterance worth a style
// critique, excluding fillers and backchannels. Heuristic: at least 2 words
// and 10 chars, except blocklisted backchannels ("mornings", "yeah me too",
// "not really", "yes please", "what?"). "That's wrong." (2 words) counts as
// full; "yeah me too" (3 words) does not. Used only by register-eligible.
func IsFullUtterance(text string) bool {
	trimmed := strings.TrimSpace(text)
	lowered := strings.ToLower(trimmed)
	// Blocklisted backchannels/fillers (exact, case-insensitive, punctuation-insensitive).
	blocked := map[string]bool{
		"mornings": true, "morning": true, "yeah me too": true, "me too": true,
		"not really": true, "yes please": true, "what?": true, "what": true,
		"not applicable": true, "kickoff": true,
	}
	norm := strings.Trim(lowered, ".!?,:; ")
	if blocked[norm] {
		return false
	}
	if len(trimmed) < 10 {
		return false
	}
	words := strings.Fields(trimmed)
	if len(words) < 2 {
		return false
	}
	return true
}

// ShouldEnhance reports whether the enhancement pass should run for this turn.
//
// The rule is deliberately narrow and explainable:
//   - off: never.
//   - always: always.
//   - corrected-or-correct: when sentence is correct or corrected.
//   - mismatch (default): only when the correction layer found no error. A
//     corrected turn already has the learner's attention; a second card about
//     style is cognitive overload, and the correction is the higher-value
//     message. A clean turn otherwise gets nothing at all, which is exactly
//     the gap this layer exists to fill.
func ShouldEnhance(trigger EnhancementTrigger, correctionStatus string) bool {
	return ShouldEnhanceWithText(trigger, correctionStatus, "")
}

// ShouldEnhanceWithText extends ShouldEnhance with the utterance text for
// register-eligible, which admits not_applicable full utterances. All other
// triggers ignore text and preserve the shipped behavior: not_applicable
// never dispatches, even under always.
func ShouldEnhanceWithText(trigger EnhancementTrigger, correctionStatus, text string) bool {
	if correctionStatus == "not_applicable" {
		if trigger == EnhancementRegisterEligible {
			return IsFullUtterance(text)
		}
		return false
	}
	switch trigger {
	case EnhancementOff:
		return false
	case EnhancementAlways:
		return true
	case EnhancementCorrectedOrCorrect:
		return correctionStatus == "correct" || correctionStatus == "corrected"
	case EnhancementRegisterEligible:
		// correct dispatches; corrected does not (same rationale as mismatch:
		// corrected turns already have the learner's attention).
		return correctionStatus == "correct"
	default:
		// mismatch (the default): only turns the correction layer left clean.
		// A corrected turn already has the learner's attention, and stacking a
		// rewrite on top is cognitive overload.
		return correctionStatus == "correct"
	}
}

// EnhancementRequest is everything the analyzer needs. It is deliberately
// small: the learner's sentence and the situation, nothing else.
type EnhancementRequest struct {
	Text      string
	Scenario  string
	Formality string
	Level     string
	// CorrectionStatus is layer 1's verdict for this turn. It is used by the
	// validator, not the prompt: whether a low naturalness score is a separate
	// obligation depends on whether the correction already rewrote the
	// sentence.
	CorrectionStatus string
}

// EnhancementResult is the parsed layer-2 output plus timing for telemetry.
type EnhancementResult struct {
	Enhancement *Enhancement
	LatencyMS   int64
	// TotalTokens is usageMetadata totalTokenCount for the pass (0 if unknown).
	// Never synthesized from prompt+candidates (candidatesTokenCount is 0 for
	// tool calls). Used for measured token accounting, never hardcoded.
	TotalTokens int
	// Err is non-nil when the pass failed. Callers degrade silently: the
	// correction is already on screen and must not be disturbed.
	Err error
	// Retried is true when the first payload violated a rule and a repair was
	// attempted. ValidatorFailure is true when the repair did not fix it and
	// the enhancement was dropped. Both are telemetry, never user-visible.
	Retried          bool
	ValidatorFailure bool
	ValidatorRule    EnhancementRule
}

// AnalyzeEnhancement runs the layer-2 pass against its own short-lived Live
// session. It is called from a goroutine, never from the audio path.
//
// The timeout is deliberately generous relative to the measured 1.3s median:
// this call is off the critical path, so waiting is cheaper than retrying, and
// a timeout degrades to "no enhancement" rather than to a wrong correction.
//
// `correctionStatus` feeds the validator: whether a low naturalness score is a
// separate obligation depends on whether layer 1 already rewrote the sentence.
func (c *Client) AnalyzeEnhancement(ctx context.Context, req EnhancementRequest) EnhancementResult {
	start := time.Now()
	if c.profileFor() != FeedbackProfileV2 {
		return EnhancementResult{Err: ErrEnhancementDisabled}
	}
	if strings.TrimSpace(req.Text) == "" {
		return EnhancementResult{Err: errors.New("empty text")}
	}
	// Defense in depth: the dispatch policy skips help requests, but the
	// analyzer must not produce a style critique for fragments ("What?",
	// "mornings", "yes please") even if a caller reaches it directly.
	// Measured before adding this: "What?" in a customer-service scenario
	// came back with two register alternatives. Full not_applicable
	// utterances ("I need your help now.") are admitted: they are blunt
	// requests that need style alternatives, and register-eligible depends
	// on this. Fragments are still rejected.
	if req.CorrectionStatus == "not_applicable" && !IsFullUtterance(req.Text) {
		return EnhancementResult{Err: errors.New("not applicable turn")}
	}
	canonicalModel, err := ValidateModel(c.model)
	if err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	c.model = canonicalModel

	conn, err := c.dialLive(ctx)
	if err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	defer conn.Close()

	setup := BidiSetupMessage{Setup: SetupConfig{
		Model:             c.model,
		Tools:             buildEnhancementTools(),
		SystemInstruction: &SystemInstruction{Parts: []Part{{Text: BuildEnhancementPrompt(req.Scenario, req.Level, req.Formality)}}},
		GenerationConfig:  &GenerationConfig{ResponseModalities: []string{"AUDIO"}},
	}}
	if err := conn.WriteJSON(setup); err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	if err := awaitSetup(ctx, conn); err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": req.Text}}); err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	args, tok, err := awaitToolArgsWithTokens(ctx, conn, "report_enhancement")
	lat := time.Since(start).Milliseconds()
	if err != nil {
		return EnhancementResult{LatencyMS: lat, TotalTokens: tok, Err: err}
	}
	enh := ParseEnhancementArgs(args, req.Scenario, req.Formality)

	// Validate, then repair once if a rule was broken.
	if v := ValidateEnhancementWithLevel(enh, req.Text, req.CorrectionStatus, req.Level, req.Scenario, req.Formality); v != nil {
		res := EnhancementResult{Retried: true, ValidatorRule: v.Rule, TotalTokens: tok}
		repaired, repairTok, repairErr := c.repairEnhancementWithTokens(ctx, conn, v, req.Scenario, req.Formality)
		res.TotalTokens += repairTok
		res.LatencyMS = time.Since(start).Milliseconds()
		if repairErr != nil || repaired == nil {
			// The repair failed: degrade to no enhancement. The correction is
			// already on screen; a broken enhancement is worse than none.
			res.ValidatorFailure = true
			return res
		}
		if v2 := ValidateEnhancementWithLevel(repaired, req.Text, req.CorrectionStatus, req.Level, req.Scenario, req.Formality); v2 != nil {
			res.ValidatorFailure = true
			res.ValidatorRule = v2.Rule
			return res
		}
		res.Enhancement = repaired
		return res
	}

	if enh == nil {
		return EnhancementResult{LatencyMS: lat, TotalTokens: tok, Err: errors.New("empty enhancement payload")}
	}
	return EnhancementResult{Enhancement: enh, LatencyMS: lat, TotalTokens: tok}
}

// repairEnhancement sends ONE targeted repair turn on the same session.
//
// Reusing the session is what makes the retry affordable: a fresh session
// would pay the ~700 ms setup handshake again, which is most of the cost of
// the whole pass. The model already has the sentence and its own previous
// answer in context, so the repair only has to correct the named rule.
func (c *Client) repairEnhancement(ctx context.Context, conn *websocket.Conn, v *EnhancementViolation, scenarioAndFormality ...string) (*Enhancement, error) {
	enh, _, err := c.repairEnhancementWithTokens(ctx, conn, v, scenarioAndFormality...)
	return enh, err
}

func (c *Client) repairEnhancementWithTokens(ctx context.Context, conn *websocket.Conn, v *EnhancementViolation, scenarioAndFormality ...string) (*Enhancement, int, error) {
	if err := conn.WriteJSON(map[string]any{
		"realtimeInput": map[string]any{"text": RepairInstruction(v)},
	}); err != nil {
		return nil, 0, fmtErr("repair write", err)
	}
	args, tok, err := awaitToolArgsWithTokens(ctx, conn, "report_enhancement")
	if err != nil {
		return nil, tok, fmtErr("repair", err)
	}
	return ParseEnhancementArgs(args, scenarioAndFormality...), tok, nil
}

// BuildEnhancementPrompt is the whole system instruction for the layer-2 call.
// Kept short on purpose: the pass is not on the critical path, but it is also
// not free, and a long prompt buys nothing here.
//
// formality is optional so existing callers keep their exact prompt; when the
// session derives one from the scenario, the model gets the same bucket the
// register check uses instead of inferring it.
func BuildEnhancementPrompt(scenario, level string, formality ...string) string {
	p := "You are an English usage analyst. The learner's sentence is given as input.\n" +
		"Assess it on two axes and call `report_enhancement` exactly once.\n\n" +
		"1. naturalness.score 0-5: 5 = a native speaker would say exactly this; " +
		"4 = natural; 3 = correct but stiff or wordy; 2 = clearly unnatural; " +
		"1 = translated word-for-word; 0 = unintelligible.\n" +
		"2. register: detected (how the learner sounded: casual|neutral|polite|formal|blunt) " +
		"versus expected (what this situation calls for), and match=true when they agree.\n\n" +
		"Offer alternatives when naturalness.score <= 3 OR register.match=false.\n" +
		"Each alternative rewrites the learner's OWN sentence -- never a new idea, never an " +
		"answer to a different question -- and needs register, text, when_to_use, why_better.\n" +
		"Give at most 2. Different registers, not two versions of the same one.\n" +
		"If naturalness.score >= 4 AND register.match=true, return alternatives as an empty " +
		"list and one short praise note. Do not invent improvements to look useful.\n" +
		"Never report grammar errors: that is a different pass."
	if scenario != "" {
		p += "\n\nSituation: " + scenario + "."
	}
	if level != "" {
		p += "\nLearner level: " + level + ". Keep alternatives within reach of this level."
		if translationRequired(level) {
			p += "\nEvery alternative MUST include translation_id: its accurate Indonesian translation."
		}
	}
	if len(formality) > 0 && strings.TrimSpace(formality[0]) != "" {
		p += "\nSituation formality: " + strings.TrimSpace(formality[0]) +
			". Judge register.match against this formality."
	}
	return p
}

// buildEnhancementTools is the layer-2 function declaration. It shares nothing
// with the correction schema, which is what keeps this call small and fast.
func buildEnhancementTools() []Tool {
	alt := SchemaProperty{
		Type:        "OBJECT",
		Description: "One rewrite of the learner's own sentence in a specific register.",
		Properties: map[string]SchemaProperty{
			"register": {
				Type: "STRING",
				Enum: []string{"casual", "neutral", "polite", "formal"},
			},
			"text":           {Type: "STRING", Description: "The full alternative sentence."},
			"when_to_use":    {Type: "STRING", Description: "The situation this wording fits."},
			"why_better":     {Type: "STRING", Description: "What improves: politeness, idiom, brevity, clarity."},
			"translation_id": {Type: "STRING", Description: "Indonesian translation (Beginner/Intermediate only)."},
		},
		Required: []string{"register", "text"},
	}
	return []Tool{{
		FunctionDeclarations: []FunctionDeclaration{{
			Name: "report_enhancement",
			Description: "Assess naturalness and register, and offer better-worded alternatives " +
				"when the sentence could be more natural or better matched to the situation.",
			Parameters: &SchemaParameters{
				Type: "OBJECT",
				Properties: map[string]SchemaProperty{
					"naturalness": {
						Type: "OBJECT",
						Properties: map[string]SchemaProperty{
							"score":      {Type: "NUMBER", Description: "0-5."},
							"assessment": {Type: "STRING", Description: "natural | slightly_stiff | unnatural | translated_literally"},
							"issue":      {Type: "STRING", Description: "One sentence naming what makes it stiff, if anything."},
						},
						Required: []string{"score", "assessment"},
					},
					"register": {
						Type: "OBJECT",
						Properties: map[string]SchemaProperty{
							"detected": {Type: "STRING", Enum: []string{"casual", "neutral", "polite", "formal", "blunt"}},
							"expected": {Type: "STRING", Enum: []string{"casual", "neutral", "polite", "formal"}},
							"match":    {Type: "BOOLEAN"},
						},
						Required: []string{"detected", "expected", "match"},
					},
					"alternatives": {
						Type:        "ARRAY",
						Description: "At most 2 rewrites. Empty when the sentence is already natural and appropriate.",
						Items:       &alt,
					},
					"praise":        {Type: "STRING", Description: "One short encouraging note, if warranted."},
					"priority_item": {Type: "STRING", Description: "The single most useful improvement, in plain English."},
				},
				Required: []string{"naturalness", "register"},
			},
		}},
	}}
}

// ErrEnhancementDisabled is returned when the profile or trigger turns layer 2
// off. Callers treat it as "nothing to do", never as a failure.
var ErrEnhancementDisabled = errors.New("enhancement disabled")

// ParseEnhancementArgs converts the raw tool args into the typed payload.
// Unknown or malformed pieces are dropped rather than propagated, because a
// partial enhancement is still useful and must never break the panel.
// Optional scenario and formality parameters allow deterministic derivation of
// register match against the acceptable-register set for the conversation state.
func ParseEnhancementArgs(args map[string]any, scenarioAndFormality ...string) *Enhancement {
	if len(args) == 0 {
		return nil
	}
	e := &Enhancement{}
	if nat, ok := args["naturalness"].(map[string]any); ok {
		e.NaturalnessScore = numOf(nat["score"])
		e.NaturalnessLabel, _ = nat["assessment"].(string)
		e.NaturalnessIssue, _ = nat["issue"].(string)
	}
	var scenario, formality string
	if len(scenarioAndFormality) > 0 {
		scenario = scenarioAndFormality[0]
	}
	if len(scenarioAndFormality) > 1 {
		formality = scenarioAndFormality[1]
	}

	if reg, ok := args["register"].(map[string]any); ok {
		e.DetectedRegister, _ = reg["detected"].(string)
		e.ExpectedRegister, _ = reg["expected"].(string)
		e.RegisterMatch, _ = reg["match"].(bool)

		det := CanonicalRegister(e.DetectedRegister)
		exp := CanonicalRegister(e.ExpectedRegister)

		// Deterministic derivation: check membership in the acceptable-register set
		// for this conversation context.
		if scenario != "" || formality != "" {
			if det != "" {
				e.RegisterMatch = IsRegisterAcceptable(det, scenario, formality)
			}
		} else if det != "" && exp != "" {
			e.RegisterMatch = (det == exp)
		}
	}
	if alts, ok := args["alternatives"].([]any); ok {
		for _, a := range alts {
			m, ok := a.(map[string]any)
			if !ok {
				continue
			}
			text := strings.TrimSpace(strOf(m["text"]))
			reg := strings.ToLower(strings.TrimSpace(strOf(m["register"])))
			if text == "" || reg == "" {
				continue
			}
			e.Alternatives = append(e.Alternatives, EnhancementAlternative{
				Register:      reg,
				Text:          text,
				WhenToUse:     strings.TrimSpace(strOf(m["when_to_use"])),
				WhyBetter:     strings.TrimSpace(strOf(m["why_better"])),
				TranslationID: strings.TrimSpace(strOf(m["translation_id"])),
			})
		}
	}
	e.Praise, _ = args["praise"].(string)
	e.PriorityItem, _ = args["priority_item"].(string)

	// Nothing actionable and no mismatch: do not send a frame the UI would
	// have to suppress anyway.
	if len(e.Alternatives) == 0 && e.Praise == "" && e.RegisterMatch {
		return nil
	}
	return e
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// numOf reads a JSON number that may arrive as float64, int or json.Number.
// The Live API sends float64; saved fixtures may carry json.Number.
func numOf(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	}
	return 0
}

// jsonArgs is a small helper so tests can build args without a map literal
// dance. It deliberately ignores errors: tests pass literals.
func jsonArgs(raw string) map[string]any {
	var m map[string]any
	_ = json.Unmarshal([]byte(raw), &m)
	return m
}

// fmtErr wraps an error with the stage that produced it, so a log line says
// "setup" or "tool" without the caller reconstructing the flow.
func fmtErr(stage string, err error) error {
	return fmt.Errorf("enhancement %s: %w", stage, err)
}
