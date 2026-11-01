/**
 * Turn-bound correction model.
 *
 * A correction belongs to exactly one user turn. The model lives here as pure
 * functions so the binding rules (which turn, when the transcript is final,
 * whether the correction still matches what the learner actually said) can be
 * unit-tested without a live Gemini socket or a Vue component.
 *
 * Invariants:
 *  - A correction is never applied to a turn whose transcript is still moving.
 *  - A correction never rewrites the transcript. If the final transcript and
 *    the corrected sentence disagree, the correction is re-anchored onto the
 *    final transcript or dropped — the bubble always shows what was heard.
 */

// Explicit .ts extension: this module is imported by node:test as well as Nuxt.
import type { ErrorSpan, TurnAnalysis } from './analysisValidator.ts'
import { normalizeCategory } from './analysisValidator.ts'

export interface TurnCorrection {
  /** Stable id: one correction per turn, so re-delivery cannot duplicate it. */
  id: string
  turnId: number
  timestamp: number
  /** The learner's final transcript for that turn (never a partial). */
  originalText: string
  /** The full corrected sentence. */
  correctedText: string
  errorSpans: ErrorSpan[]
  category: string
  /** One short rule, shown under the sentence. */
  shortExplanation: string
  /** The "Why?" body: why the original is wrong, in simple language. */
  longExplanation: string
  saved: boolean
}

/**
 * How long a user turn may stay "Checking…" before it resolves silently.
 * Bounds the spinner when the model never calls the tool (or the call is lost).
 */
export const CORRECTION_WINDOW_MS = 12_000

/**
 * A user turn's transcript is final once no new words have arrived for this
 * long. Gemini streams input transcription in pieces after activityEnd, so
 * "the turn ended" is not the same as "the words are all in".
 */
export const TRANSCRIPT_SETTLE_MS = 1_200

export type CorrectionDecision =
  | { action: 'apply'; analysis: TurnAnalysis; reason: 'exact' | 'extended' | 'reanchored' }
  | { action: 'hold'; reason: 'not-final' }
  | { action: 'drop'; reason: 'empty-transcript' | 'no-matching-span' | 'no-op' }

/** Lowercase, collapse whitespace, drop sentence punctuation for comparison. */
export function normalizeCorrectionText(value?: string): string {
  return (value || '')
    .replace(/[.!?,;:"'“”‘’]/g, '')
    .replace(/\s+/g, ' ')
    .trim()
    .toLowerCase()
}

function indexOfInsensitive(haystack: string, needle: string): number {
  if (!needle) return -1
  return haystack.toLowerCase().indexOf(needle.toLowerCase())
}

/** Replace the first case-insensitive occurrence, preserving the rest. */
export function replaceFirstInsensitive(
  haystack: string,
  needle: string,
  replacement: string
): string {
  const idx = indexOfInsensitive(haystack, needle)
  if (idx === -1) return haystack
  return haystack.slice(0, idx) + replacement + haystack.slice(idx + needle.length)
}

/**
 * Decide what to do with a correction payload for one user turn.
 *
 * `finalText` is the turn's transcript as the learner will see it. When the
 * model's `original` differs from it, the correction is kept only if every
 * error span still exists in the final text; then the corrected sentence is
 * rebuilt from the final text so the panel and the bubble describe the same
 * sentence.
 */
export function decideCorrection(input: {
  analysis: TurnAnalysis | null | undefined
  finalText: string
  isFinal: boolean
}): CorrectionDecision {
  const { analysis, finalText, isFinal } = input
  if (!analysis) return { action: 'drop', reason: 'no-op' }
  // Never apply against a moving transcript: that is how a truncated ASR
  // fragment ends up annotated as if it were the whole sentence.
  if (!isFinal) return { action: 'hold', reason: 'not-final' }
  if (analysis.status !== 'corrected' || analysis.errors.length === 0) {
    return { action: 'drop', reason: 'no-op' }
  }

  const final = (finalText || '').trim()
  if (!final) return { action: 'drop', reason: 'empty-transcript' }

  const sameSentence =
    normalizeCorrectionText(final) === normalizeCorrectionText(analysis.original)
  if (sameSentence) return { action: 'apply', analysis, reason: 'exact' }

  // The model heard more than the ASR streamed ("Can I using" vs "Can I use a
  // card?"). That is a repair of a truncated transcript, not a paraphrase, so
  // take the model's full sentence — it is the utterance the learner produced.
  if (isTruncatedPrefix(final, analysis.original)) {
    return { action: 'apply', analysis, reason: 'extended' }
  }

  // Otherwise the transcript and the corrected sentence disagree. Keep the
  // correction only where it still describes the words on screen.
  const spans = analysis.errors.filter(
    (e) => e.span_original && indexOfInsensitive(final, e.span_original) !== -1
  )
  if (spans.length === 0) return { action: 'drop', reason: 'no-matching-span' }

  let corrected = final
  for (const span of spans) {
    corrected = replaceFirstInsensitive(corrected, span.span_original, span.span_corrected)
  }
  if (normalizeCorrectionText(corrected) === normalizeCorrectionText(final)) {
    return { action: 'drop', reason: 'no-op' }
  }

  return {
    action: 'apply',
    analysis: { status: 'corrected', original: final, corrected_full: corrected, errors: spans },
    reason: 'reanchored',
  }
}

/**
 * True when `finalText` is a word-prefix of `original` — the signature of an
 * ASR stream that stopped early rather than a model that invented a sentence.
 * The final transcript must be at least two words and clearly shorter.
 */
export function isTruncatedPrefix(finalText: string, original: string): boolean {
  const final = normalizeCorrectionText(finalText)
  const whole = normalizeCorrectionText(original)
  if (!final || !whole) return false
  if (final.split(' ').length < 2) return false
  if (whole.length <= final.length) return false
  return whole.startsWith(final + ' ') || whole.startsWith(final)
}

/** Build the stored correction for a turn. Pure: pass `now`/`id` in tests. */
export function createTurnCorrection(input: {
  turnId: number
  analysis: TurnAnalysis
  timestamp?: number
  saved?: boolean
}): TurnCorrection {
  const { turnId, analysis } = input
  const timestamp = input.timestamp ?? Date.now()
  const primary = analysis.errors[0]
  return {
    id: `c_${turnId}_${timestamp}`,
    turnId,
    timestamp,
    originalText: analysis.original,
    correctedText: analysis.corrected_full,
    errorSpans: analysis.errors,
    category: normalizeCategory(primary?.category),
    shortExplanation: primary?.rule || '',
    longExplanation: primary?.why_wrong || primary?.rule || '',
    saved: input.saved === true,
  }
}

export function correctionCountLabel(count: number): string {
  if (count <= 0) return ''
  return count === 1 ? '1 correction' : `${count} corrections`
}

/** 1-based position of a category among the session's corrections. */
export function categoryOccurrence(corrections: TurnCorrection[], category?: string): number {
  if (!category) return 0
  const norm = normalizeCategory(category)
  return corrections.filter((c) => normalizeCategory(c.category) === norm).length
}

/**
 * Repeat marker for a category that keeps coming back. Returns null for the
 * first occurrence (no noise on a learner's first mistake).
 */
export function repeatMarker(occurrence: number, label: string): string | null {
  if (occurrence < 2) return null
  const suffix = occurrence === 2 ? '2nd' : occurrence === 3 ? '3rd' : `${occurrence}th`
  return `This is the ${suffix} time this session you've hit ${label}.`
}
