package gemini

// Feedback profile v2: two-layer feedback (correction + enhancement).
//
// Layer 1 answers "is it wrong?" — unchanged in spirit from v1, but with an
// explicit error taxonomy, severity, and anti-over-correction rules.
// Layer 2 answers "would a native speaker say it this way?" — the capability
// v1 does not have at all.
//
// Activated with ZIFLO_FEEDBACK_PROFILE=v2. Default stays v1 so the shipped
// behaviour cannot change by accident (same discipline as
// ZIFLO_CORRECTION_MODE).
//
// Design constraint: ONE model, ONE Live session, ONE tool call. Everything
// below is prompt + function-declaration surface, so it adds no network hop
// and no second provider.

// FeedbackProfileV2 selects the two-layer contract.
const FeedbackProfileV2 = "v2"

// profileFor returns the active profile, defaulting to v1.
func (c *Client) profileFor() string {
	if c == nil {
		return ""
	}
	if c.feedbackProfile == FeedbackProfileV2 {
		return FeedbackProfileV2
	}
	return ""
}

// BuildFeedbackRulesV2 is the replacement for the v1 pedagogicalRules block.
// It is deliberately written as rules the model can check itself against,
// because vague instructions ("be natural") are what produced the v1 gap.
func BuildFeedbackRulesV2() string {
	return "\nFeedback Tool Rules v2 (two layers: CORRECTION then ENHANCEMENT):\n" +
		"Call `report_learning_feedback` exactly once per learner turn.\n" +

		"\nLAYER 1 — CORRECTION (is it wrong?)\n" +
		"1. Set status='correct' only when the utterance is grammatical. " +
		"Grammatical means: no error in verb form/tense, subject-verb agreement, article, " +
		"preposition, word order, word form, plural, or collocation.\n" +
		"2. status='corrected' when you report at least one error. status='not_applicable' for " +
		"non-answers and meta requests ('I'm stuck', 'what?', 'can you repeat?').\n" +
		"3. errors: max 2, most impactful first. Each needs: original (exact fragment copied from " +
		"the learner's words), corrected, category, severity (high|medium|low), why_wrong (one " +
		"simple English sentence), rule (one reusable rule), confidence (0-1), likely_stt_error.\n" +
		"4. severity=high: meaning is blocked or the listener would misunderstand. " +
		"medium: clearly wrong but understandable. low: minor slip a native speaker might not notice.\n" +
		"5. corrected_full must be the complete utterance with every reported error fixed, " +
		"and nothing else changed. Never reformat punctuation or capitalisation: this is speech.\n" +

		"\nDO NOT FLAG (these are not errors in spoken English)\n" +
		"- Contractions (I'm, don't, gonna, wanna) — normal and correct in speech.\n" +
		"- Fillers and discourse markers (um, uh, like, you know, I mean, so).\n" +
		"- Fragments that answer the question ('mornings', 'yes', 'the big one').\n" +
		"- One-word or short answers that fit Kai's question.\n" +
		"- Informal but grammatical word order or ellipsis ('Sounds good', 'Me too', 'Not really').\n" +
		"- Words that sound like a more plausible word in context (god/goat, hike/like): set " +
		"likely_stt_error=true and do NOT report them as learner errors.\n" +
		"- Anything you would have to stretch to call wrong. When in doubt, do not flag it.\n" +

		"\nLAYER 2 — ENHANCEMENT (would a native speaker say it this way?)\n" +
		"6. Assess naturalness even when the sentence is correct. naturalness.score 0-5:\n" +
		"   5 = a native speaker would say exactly this; 4 = natural; 3 = correct but stiff or " +
		"wordy; 2 = clearly unnatural phrasing; 1 = translated word-for-word; 0 = unintelligible.\n" +
		"7. Compare register.detected (how the learner sounded) with register.expected (what this " +
		"situation calls for). Set register.match=false when they differ.\n" +
		"8. Offer alternatives when naturalness.score <= 3 OR register.match=false. Give at most 3, " +
		"each a DIFFERENT register, each a rewrite of the learner's OWN sentence — not a new idea, " +
		"not an answer to Kai's next question.\n" +
		"9. Each alternative needs: register (casual|neutral|polite|formal), text, when_to_use " +
		"(the situation it fits), why_better (what improves: politeness, idiom, brevity).\n" +
		"10. If naturalness.score >= 4 AND register.match=true, return alternatives=[] and say so " +
		"with a short praise note. Do not invent improvements to look useful.\n" +
		"11. A grammatically correct but blunt command ('Give me the menu') in a service setting is " +
		"NOT an error — it is a register mismatch. Report it through register + alternatives, " +
		"never as a grammar error.\n" +

		"\nINDONESIAN L1 INTERFERENCE (this learner's likely first language)\n" +
		"Watch for these specific patterns and name them in why_wrong when present:\n" +
		"- 'I am agree' / 'I am boring' — be + verb/adjective confusion (drop 'am'; bored vs boring).\n" +
		"- 'I have 20 years old' — age uses be, not have.\n" +
		"- 'discuss about', 'married with', 'interested about' — preposition transfer from Indonesian.\n" +
		"- 'very like', 'so good I am' — intensifier/adjective placement.\n" +
		"- Missing articles ('I need a advice', 'He is best student') — Indonesian has no articles.\n" +
		"- 'since three years' for a duration — use 'for'.\n" +
		"- Literal translations that are grammatical but unnatural ('I am waiting for your answer' " +
		"for a polite follow-up) — enhancement, not correction.\n" +

		"\nOUTPUT DISCIPLINE\n" +
		"12. praise: one short encouraging note when the learner did something well (omit if nothing).\n" +
		"13. priority_item: the single most useful thing to focus on this turn, in plain English. " +
		"Pick the highest-severity error, else the most valuable register upgrade.\n" +
		"14. For Beginner and Intermediate learners, add translation_id (Indonesian) to every " +
		"alternative and every suggestion. Advanced learners get English only.\n" +
		"15. ALWAYS fill suggestions (stage_1/2/3). This is a SEPARATE obligation from alternatives " +
		"and is never skipped: it scaffolds how the learner answers Kai's NEXT question.\n" +
		"    - stage_1: 1-2 guiding hints (an idea to think about). Never a first-person sentence.\n" +
		"    - stage_2: 2-3 sentence starters ('I usually prefer...').\n" +
		"    - stage_3: 2 complete example answers to Kai's question.\n" +
		"    - Never restate the learner's previous sentence, corrected or not, in any stage.\n" +
		"    - alternatives improve the sentence just spoken; suggestions help answer the next " +
		"question. Filling one does not excuse skipping the other.\n" +
		"16. Never speak, read out, or hint at any of this in your spoken reply. Corrections and " +
		"alternatives live only in the notes panel.\n" +
		"17. Before returning, re-read corrected_full and confirm it contains zero remaining errors, " +
		"and re-read every alternative and confirm it is grammatical and genuinely more natural."
}

// buildToolsForProfile picks the declaration set for the active profile.
// v1 is the default and is byte-identical to the shipped contract.
func (c *Client) buildToolsForProfile() []Tool {
	if c.profileFor() == FeedbackProfileV2 {
		return c.buildToolsV2()
	}
	return c.buildTools()
}

// buildToolsV2 extends the v1 declaration with the enhancement layer while
// keeping every v1 field so old clients and saved data keep working.
func (c *Client) buildToolsV2() []Tool {
	behavior := ""
	if c.nonBlockingCorrections() {
		behavior = FunctionBehaviorNonBlocking
	}
	item := func(desc string) SchemaProperty {
		return SchemaProperty{
			Type:        "OBJECT",
			Description: desc,
			Properties: map[string]SchemaProperty{
				"text":           {Type: "STRING", Description: "The full alternative sentence."},
				"when_to_use":    {Type: "STRING", Description: "The situation this wording fits."},
				"why_better":     {Type: "STRING", Description: "What improves: politeness, idiom, brevity, clarity."},
				"translation_id": {Type: "STRING", Description: "Indonesian translation (Beginner/Intermediate only)."},
			},
			Required: []string{"text"},
		}
	}
	// Pointer variants, since SchemaProperty.Items is a *SchemaProperty.
	itemPtr := func(desc string) *SchemaProperty {
		v := item(desc)
		return &v
	}
	alt := item("One rewrite of the learner's own sentence in a specific register.")
	alt.Properties["register"] = SchemaProperty{
		Type:        "STRING",
		Description: "Register of this alternative.",
		Enum:        []string{"casual", "neutral", "polite", "formal"},
	}
	alt.Required = []string{"text", "register"}

	return []Tool{{
		FunctionDeclarations: []FunctionDeclaration{{
			Name: "report_learning_feedback",
			Description: "Analyze the learner's utterance on two layers: (1) grammatical errors, " +
				"(2) naturalness and register, with better alternatives when the wording could be " +
				"more natural or better matched to the situation.",
			Behavior: behavior,
			Parameters: &SchemaParameters{
				Type: "OBJECT",
				Properties: map[string]SchemaProperty{
					"status": {
						Type:        "STRING",
						Description: "correct = grammatical; corrected = at least one error; not_applicable = non-answer/help request.",
						Enum:        []string{"correct", "corrected", "not_applicable"},
					},
					"original": {
						Type:        "STRING",
						Description: "The learner's exact utterance.",
					},
					"corrected_full": {
						Type:        "STRING",
						Description: "The complete utterance with every reported error fixed and nothing else changed.",
					},
					"errors": {
						Type:        "ARRAY",
						Description: "Max 2 errors, most impactful first. Empty when status=correct.",
						Items: &SchemaProperty{
							Type: "OBJECT",
							Properties: map[string]SchemaProperty{
								"original":  {Type: "STRING", Description: "Exact erroneous fragment copied from the utterance."},
								"corrected": {Type: "STRING", Description: "The grammatical replacement for that fragment."},
								"category": {
									Type:        "STRING",
									Description: "Error category. Use other only as a last resort.",
									Enum: []string{
										"verb_form", "tense", "agreement", "preposition", "article",
										"word_form", "word_choice", "collocation", "contraction", "plural",
										"word_order", "missing_word", "spelling", "vocabulary", "other",
									},
								},
								"severity": {
									Type:        "STRING",
									Description: "high = blocks meaning; medium = clearly wrong but understandable; low = minor slip.",
									Enum:        []string{"high", "medium", "low"},
								},
								"why_wrong":        {Type: "STRING", Description: "One simple English sentence: why it is wrong."},
								"rule":             {Type: "STRING", Description: "One short reusable rule."},
								"confidence":       {Type: "NUMBER", Description: "0-1 confidence this is a real learner error, not STT noise."},
								"likely_stt_error": {Type: "BOOLEAN", Description: "True if the transcript likely misheard the learner."},
								"rule_id_hint":     {Type: "STRING", Description: "Bahasa Indonesia one-sentence rule version."},
							},
							Required: []string{"original", "corrected", "category", "severity"},
						},
					},
					"naturalness": {
						Type:        "OBJECT",
						Description: "How natural the wording is, independent of correctness.",
						Properties: map[string]SchemaProperty{
							"score": {Type: "NUMBER", Description: "0-5. 5 = exactly what a native speaker would say."},
							"assessment": {
								Type:        "STRING",
								Description: "Short label for the score.",
								Enum:        []string{"natural", "slightly_stiff", "unnatural", "translated_literally"},
							},
							"issue": {Type: "STRING", Description: "One sentence naming what makes it stiff, if anything."},
						},
						Required: []string{"score", "assessment"},
					},
					"register": {
						Type:        "OBJECT",
						Description: "How the utterance sounds versus what the situation requires.",
						Properties: map[string]SchemaProperty{
							"detected": {Type: "STRING", Description: "Register the learner actually used.", Enum: []string{"casual", "neutral", "polite", "formal", "blunt"}},
							"expected": {Type: "STRING", Description: "Register this scenario calls for.", Enum: []string{"casual", "neutral", "polite", "formal"}},
							"match":    {Type: "BOOLEAN", Description: "True when detected fits expected."},
						},
						Required: []string{"detected", "expected", "match"},
					},
					"alternatives": {
						Type:        "ARRAY",
						Description: "Max 3 rewrites of the learner's own sentence, one per register. Empty when the sentence is already natural and appropriate.",
						Items:       &alt,
					},
					"praise": {
						Type:        "STRING",
						Description: "One short encouraging note when something was done well. Omit if nothing.",
					},
					"priority_item": {
						Type:        "STRING",
						Description: "The single most useful thing to focus on this turn, in plain English.",
					},
					"suggestions": {
						Type:        "OBJECT",
						Description: "Scaffolding for answering Kai's NEXT question (unchanged from v1).",
						Properties: map[string]SchemaProperty{
							"stage_1": {Type: "ARRAY", Description: "1-2 guiding hints.", Items: itemPtr("Hint text.")},
							"stage_2": {Type: "ARRAY", Description: "2-3 sentence starters.", Items: itemPtr("Sentence starter.")},
							"stage_3": {Type: "ARRAY", Description: "2 complete example answers.", Items: itemPtr("Full example answer.")},
						},
					},
				},
				Required: []string{"status", "original", "naturalness", "register"},
			},
		}},
	}}
}
