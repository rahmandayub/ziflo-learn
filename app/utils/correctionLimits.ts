/**
 * Tunable thresholds for the correction pipeline.
 *
 * These are named here, in one place, because each one encodes a product
 * judgement rather than an implementation detail. Changing one changes what
 * learners see, so they should be reviewable in a diff and testable directly.
 */

/**
 * How long a user turn's transcript must stay quiet before it counts as final.
 *
 * Gemini streams input transcription in pieces after the turn ends, so "the
 * turn ended" is not "the words are all in". A correction is never applied
 * against a transcript that is still moving: that is how a cut-off fragment
 * ("Can I using") gets annotated as if it were the whole sentence.
 *
 * Lower  -> corrections appear sooner, but risk landing on a partial sentence.
 * Higher -> safer against truncation, but the learner waits longer.
 */
export const TRANSCRIPT_SETTLE_MS = 1_200

/**
 * Upper bound on how long a turn may show "Checking…".
 *
 * Bounds the spinner when the model never calls the tool, the call is lost, or
 * the correction is dropped. Without it a lost tool call leaves the bubble
 * pulsing forever.
 */
export const CORRECTION_WINDOW_MS = 20_000

/**
 * How many times the learner may press Hint in one session.
 *
 * Bounds the explicit "just tell me" shortcut without touching the suggestions
 * the model offers on its own, which arrive unasked and are not counted.
 */
export const MAX_MANUAL_HINTS = 6
