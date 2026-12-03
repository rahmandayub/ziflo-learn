package gemini

import (
	"strings"
)

// ParseLearningFeedbackArgs converts the raw arguments of a report_learning_feedback
// tool call into a structured LearningFeedbackData payload, applying normalization,
// error filtering, and status derivation.
func ParseLearningFeedbackArgs(args map[string]interface{}) LearningFeedbackData {
	if len(args) == 0 {
		return LearningFeedbackData{}
	}

	status, _ := args["status"].(string)
	orig, _ := args["original"].(string)
	correctedFull, _ := args["corrected_full"].(string)
	repl, _ := args["replacement"].(string)
	feed, _ := args["feedback"].(string)
	cat, _ := args["category"].(string)

	orig = sanitizeOriginal(orig)
	repl = sanitizeOriginal(repl)

	var errDetails []ErrorDetail
	if rawErrors, ok := args["errors"].([]interface{}); ok {
		for _, item := range rawErrors {
			if errMap, ok := item.(map[string]interface{}); ok {
				sOrig, _ := errMap["span_original"].(string)
				sCorr, _ := errMap["span_corrected"].(string)
				// Tahap-2 canonical keys; fall back to legacy span_*.
				if o, _ := errMap["original"].(string); o != "" && sOrig == "" {
					sOrig = o
				}
				if co, _ := errMap["corrected"].(string); co != "" && sCorr == "" {
					sCorr = co
				}
				cCat, _ := errMap["category"].(string)
				cRule, _ := errMap["rule"].(string)
				whyWrong, _ := errMap["why_wrong"].(string)
				exCorr, _ := errMap["example_correct"].(string)
				exIncorr, _ := errMap["example_incorrect"].(string)
				var conf float64
				switch v := errMap["confidence"].(type) {
				case float64:
					conf = v
				case float32:
					conf = float64(v)
				case int:
					conf = float64(v)
				}
				stt, _ := errMap["likely_stt_error"].(bool)

				sOrig = sanitizeOriginal(sOrig)
				sCorr = sanitizeOriginal(sCorr)
				if sOrig != "" || sCorr != "" {
					errDetails = append(errDetails, ErrorDetail{
						SpanOriginal:     sOrig,
						SpanCorrected:    sCorr,
						Original:         sOrig,
						Corrected:        sCorr,
						Category:         cCat,
						Rule:             cRule,
						WhyWrong:         whyWrong,
						Confidence:       conf,
						LikelySTTError:   stt,
						ExampleCorrect:   exCorr,
						ExampleIncorrect: exIncorr,
					})
				}
			}
		}
	}

	// Fallback if legacy fields were used
	if len(errDetails) == 0 && orig != "" && repl != "" {
		errDetails = append(errDetails, ErrorDetail{
			SpanOriginal:     orig,
			SpanCorrected:    repl,
			Original:         orig,
			Corrected:        repl,
			Category:         cat,
			Rule:             feed,
			ExampleCorrect:   repl,
			ExampleIncorrect: orig,
		})
	}

	// Tahap-2 server-side validation: drop STT noise,
	// low-confidence, identical, and duplicate-word corrections.
	if len(errDetails) > 0 {
		kept, _ := FilterCorrections(errDetails)
		errDetails = kept
	}

	if correctedFull == "" {
		if repl != "" {
			correctedFull = repl
		} else {
			correctedFull = orig
		}
	}

	isKickoff := strings.EqualFold(strings.TrimSpace(orig), "kickoff")
	if isKickoff {
		status = "not_applicable"
		errDetails = nil
	} else {
		hasDiff := correctedFull != "" && !strings.EqualFold(strings.TrimSpace(orig), strings.TrimSpace(correctedFull))
		// gemini-4-live sometimes labels a real correction as "not_applicable"
		// or "correct" while still supplying valid error spans and a changed
		// corrected_full. Derive status="corrected" whenever real edits survive
		// filtering so valid feedback is never hidden or mislabeled "Looks good".
		if len(errDetails) > 0 && hasDiff {
			if status == "" || status == "correct" || status == "not_applicable" {
				status = "corrected"
			}
		} else if status == "" {
			status = "correct"
		}
	}

	// Self-verification fallback: if corrected_full equals original and not meta/kickoff, status is correct
	if status != "not_applicable" && strings.EqualFold(strings.TrimSpace(orig), strings.TrimSpace(correctedFull)) {
		status = "correct"
	}
	if status == "correct" {
		errDetails = nil
	}

	var turnSugg *TurnSuggestions
	if rawSugg, ok := args["suggestions"].(map[string]interface{}); ok {
		parseItems := func(key string) []SuggestionItem {
			var res []SuggestionItem
			if list, ok := rawSugg[key].([]interface{}); ok {
				for _, itm := range list {
					if itemMap, ok := itm.(map[string]interface{}); ok {
						txt, _ := itemMap["text"].(string)
						if strings.TrimSpace(txt) != "" {
							res = append(res, SuggestionItem{
								Text: strings.TrimSpace(txt),
							})
						}
					}
				}
			}
			return res
		}
		s1 := parseItems("stage_1")
		s2 := parseItems("stage_2")
		s3 := parseItems("stage_3")
		if len(s1) > 0 || len(s2) > 0 || len(s3) > 0 {
			turnSugg = &TurnSuggestions{
				Stage1: s1,
				Stage2: s2,
				Stage3: s3,
			}
		}
	}

	return LearningFeedbackData{
		Status:            status,
		Original:          orig,
		CorrectedFull:     correctedFull,
		Errors:            errDetails,
		Suggestions:       turnSugg,
		LegacyOriginal:    orig,
		LegacyReplacement: repl,
		LegacyFeedback:    feed,
		LegacyCategory:    cat,
	}
}
