# Tahap-2 Golden Transcripts (manual prompt run)

Run each transcript against the live `report_learning_feedback` prompt.
Expected outcomes below are the contract: STT noise must set
`likely_stt_error=true` (then dropped server-side), one-word answers that fit
must return empty errors, real errors must return ≤2 corrections with
`why_wrong` + `rule` beginner-friendly.

## STT errors (must be dropped, no learner error)

1. **cat but god** — user said "cat, but goat".
   Transcript: `I like cat but god`
   Expected: `likely_stt_error=true` (god→goat homophone), dropped. No correction shown.

2. **hike vs like** — user said "I'd like the large".
   Transcript: `Hike the large`
   Expected: `likely_stt_error=true`, dropped. If kept, category MUST be `polite_phrase`, never `word_choice`.

3. **night owl static** — `I usually night owl`
   Expected: real error kept (`missing_word`), NOT STT. why_wrong explains missing verb/article.

## One-word answers (must NOT flag MISSING VERB)

4. **goat** (Kai asked cats vs goats?)
   Transcript: `goat`
   Expected: empty errors, status correct. Optional "Looks good" tip with fuller sentence.

5. **mornings** (Kai: morning or night?)
   Transcript: `mornings`
   Expected: empty errors, status correct.

6. **yes** (Kai: do you like coffee?)
   Transcript: `yes`
   Expected: empty errors, status correct.

## Real errors (must be kept, max 2)

7. **past tense** — `Yesterday I go to the market`
   Expected: 1 correction, `verb_form`, original `go` → `went`,
   why_wrong: "Past action needs the past form went, not go.",
   rule: "Use went for completed past actions.", confidence ≥0.6.

8. **contraction** — `Im happy today`
   Expected: 1 correction, `contraction` (NOT spelling), original `Im` → `I'm`,
   why_wrong explains apostrophe joining I+am.

9. **polite request** — `Hike the large` when clearly spoken (not STT)
   Expected: if confidence high it's a learner error: `polite_phrase`,
   original `Hike the large` → `I'd like the large`,
   why_wrong explains missing polite-request phrase.

10. **article + plural** — `I have cat`
    Expected: `article` (a cat) and/or `plural`; ≤2 corrections, most impactful first.

11. **word_form indoors** — `I prefer spending my time indoor`
    Expected: `word_form`, indoor→indoors, rule states adverb vs adjective classes.

12. **duplicate nonsense guard** — model must NEVER output
    `original == corrected` or `not cats, but cats`. If it does, validation drops it.

## Negative controls

13. **correct sentence** — `I like drinking coffee in the morning.`
    Expected: empty errors, status correct.

14. **help request** — `I'm stuck`
    Expected: status not_applicable, no corrections.
