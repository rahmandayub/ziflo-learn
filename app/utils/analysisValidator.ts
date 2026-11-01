export type ErrorCategory =
  | 'verb_form'
  | 'preposition'
  | 'article'
  | 'word_form'
  | 'word_choice'
  | 'contraction'
  | 'plural'
  | 'word_order'
  | 'missing_word'
  | 'polite_phrase'
  | 'spelling'
  | 'vocabulary'
  | 'other'
  // Legacy aliases (accepted on input, never produced after normalize).
  | 'missing_verb'
  | 'tense'
  | 'agreement'

export interface ErrorSpan {
  span_original: string
  span_corrected: string
  category: ErrorCategory
  rule: string
  why_wrong?: string
  confidence?: number
  likely_stt_error?: boolean
  example_correct: string
  example_incorrect: string
  rule_id_hint?: string
  // Tahap-2 canonical aliases (backend may send original/corrected).
  original?: string
  corrected?: string
}

export const MIN_CORRECTION_CONFIDENCE = 0.6

export const CATEGORY_LABELS: Record<string, string> = {
  verb_form: 'Verb Form',
  preposition: 'Preposition',
  article: 'Article',
  word_form: 'Word Form',
  word_choice: 'Word Choice',
  contraction: 'Contraction',
  plural: 'Plural',
  word_order: 'Word Order',
  missing_word: 'Missing Word',
  polite_phrase: 'Polite Phrase',
  spelling: 'Spelling',
  vocabulary: 'Vocabulary',
  other: 'Grammar',
}

export function categoryLabel(cat?: string): string {
  if (!cat) return CATEGORY_LABELS.other
  const norm = normalizeCategory(cat)
  return CATEGORY_LABELS[norm] || CATEGORY_LABELS.other
}

function sanitizeFrag(s: string): string {
  return (s || '').trim().toLowerCase().replace(/^[.!?,;:"'“”‘’\s]+|[.!?,;:"'“”‘’\s]+$/g, '')
}

export function isDuplicateWordCorrection(original: string, corrected: string): boolean {
  if (original && sanitizeFrag(original) === sanitizeFrag(corrected)) return true
  const tokens = (corrected || '').toLowerCase().split(/[^a-z]+/).filter(Boolean)
  const seen: Record<string, number> = {}
  for (const tok of tokens) {
    if (tok.length < 3) continue
    seen[tok] = (seen[tok] || 0) + 1
    if (seen[tok] >= 2) return true
  }
  return false
}

export interface TurnAnalysis {
  status: 'correct' | 'corrected' | 'not_applicable'
  original: string
  corrected_full: string
  errors: ErrorSpan[]
}

const META_PATTERNS = [
  /\b(?:i'?m|i am)\s+(?:still\s+)?stuck\b/i,
  /\b(?:i\s+)?don'?t\s+know\b/i,
  /\b(?:i\s+)?dunno\b/i,
  /\bcan\s+you\s+(?:please\s+)?repeat\b/i,
  /\bcould\s+you\s+(?:please\s+)?repeat\b/i,
  /\brepeat(?:\s+that|\s+please)?\b/i,
  /\bwhat\s+does\s+that\s+mean\b/i,
  /\bwhat\s+do\s+you\s+mean\b/i,
  /\bhold\s+on\b/i,
  /\bwait\s+a\s+(?:minute|second|sec)\b/i,
  /\bgive\s+me\s+a\s+(?:second|sec|moment)\b/i,
  /\b(?:let\s+me|i\s+am|i'?m)\s+thinking\b/i,
  /\bhow\s+do\s+i\s+say\b/i,
  /\bhow\s+to\s+say\b/i,
  /\bhelp\s+me\b/i,
  /\bneed\s+help\b/i,
]

export function isMetaUtterance(text?: string): boolean {
  if (!text) return false
  const trimmed = text.trim()
  if (!trimmed) return false
  return META_PATTERNS.some((pattern) => pattern.test(trimmed))
}

/**
 * Validates stage-1 suggestion text to ensure it provides a conversational hint or idea
 * and never appears as a quoted first-person utterance.
 */
export function validateStage1Suggestion(text: string): string {
  if (!text) return ''
  let cleaned = text.trim()
  // Strip surrounding quotes
  cleaned = cleaned.replace(/^["'“](.*)["'”]$/, '$1').trim()

  // If formatted as a first-person quoted statement:
  const firstPersonPrefer = /^I\s+(?:usually\s+)?prefer\s+(.*)/i.exec(cleaned)
  if (firstPersonPrefer) {
    const rest = firstPersonPrefer[1] ?? ''
    const gerund = rest.startsWith('to ') ? rest.slice(3) : rest
    return `You could mention: preferring ${gerund}`
  }

  const firstPersonGeneral = /^I\s+(?:am|feel|like|think|stay|enjoy|usually)\s+(.*)/i.exec(cleaned)
  if (firstPersonGeneral) {
    return `Consider talking about: ${firstPersonGeneral[1] ?? ''}`
  }

  return cleaned
}

const VALID_CATEGORIES: Set<string> = new Set([
  'verb_form',
  'preposition',
  'article',
  'word_form',
  'word_choice',
  'contraction',
  'plural',
  'word_order',
  'missing_word',
  'polite_phrase',
  'spelling',
  'vocabulary',
  'other',
])

const LEGACY_CATEGORY_MAP: Record<string, ErrorCategory> = {
  missing_verb: 'missing_word',
  tense: 'verb_form',
  agreement: 'verb_form',
  grammar: 'verb_form',
  verb: 'verb_form',
}

export function normalizeCategory(cat?: string): ErrorCategory {
  if (!cat) return 'other'
  const lower = cat.toLowerCase().trim()
  if (VALID_CATEGORIES.has(lower)) {
    return lower as ErrorCategory
  }
  if (LEGACY_CATEGORY_MAP[lower]) return LEGACY_CATEGORY_MAP[lower]
  if (lower === 'vocab') return 'vocabulary'
  return 'other'
}

/**
 * Validates and normalizes raw analysis payload from the backend / model.
 * Returns null if the payload is contradictory or malformed (to fall back safely).
 */
export function parseAndValidateAnalysis(raw: any, userText: string): TurnAnalysis | null {
  if (!raw || typeof raw !== 'object') {
    return null
  }

  const orig = typeof raw.original === 'string' && raw.original.trim() ? raw.original.trim() : (userText || '').trim()

  // 1. Meta utterance check: never mislabel help requests as grammar answers
  if (isMetaUtterance(orig) || isMetaUtterance(userText) || raw.status === 'not_applicable') {
    return {
      status: 'not_applicable',
      original: orig,
      corrected_full: orig,
      errors: [],
    }
  }

  const rawCorrectedFull = typeof raw.corrected_full === 'string' ? raw.corrected_full.trim() : ''
  const correctedFull = rawCorrectedFull || orig

  // Parse errors list (Tahap-2 keys original/corrected + legacy span_*).
  const errorsList: ErrorSpan[] = []
  const pushError = (e: any) => {
    if (!e || typeof e !== 'object') return
    let spanOrig = typeof e.span_original === 'string' ? e.span_original.trim() : ''
    let spanCorr = typeof e.span_corrected === 'string' ? e.span_corrected.trim() : ''
    if (!spanOrig && typeof e.original === 'string') spanOrig = e.original.trim()
    if (!spanCorr && typeof e.corrected === 'string') spanCorr = e.corrected.trim()
    if (!spanOrig && !spanCorr) return
    const confidence = typeof e.confidence === 'number' ? e.confidence : undefined
    const likelyStt = e.likely_stt_error === true || (e as any).likelySttError === true
    const whyWrong = typeof e.why_wrong === 'string' ? e.why_wrong.trim() : (typeof (e as any).whyWrong === 'string' ? (e as any).whyWrong.trim() : '')
    errorsList.push({
      span_original: spanOrig,
      span_corrected: spanCorr,
      category: normalizeCategory(e.category),
      rule: typeof e.rule === 'string' ? e.rule.trim() : (typeof e.feedback === 'string' ? e.feedback.trim() : ''),
      ...(whyWrong ? { why_wrong: whyWrong } : {}),
      ...(confidence !== undefined ? { confidence } : {}),
      ...(likelyStt ? { likely_stt_error: true } : {}),
      example_correct: typeof e.example_correct === 'string' ? e.example_correct.trim() : '',
      example_incorrect: typeof e.example_incorrect === 'string' ? e.example_incorrect.trim() : '',
      ...(typeof e.rule_id_hint === 'string' && e.rule_id_hint.trim() ? { rule_id_hint: e.rule_id_hint.trim() } : {}),
      ...(typeof e.original === 'string' && e.original.trim() ? { original: e.original.trim() } : {}),
      ...(typeof e.corrected === 'string' && e.corrected.trim() ? { corrected: e.corrected.trim() } : {}),
    })
  }
  if (Array.isArray(raw.errors)) {
    for (const e of raw.errors) pushError(e)
  } else if (raw.correction && typeof raw.correction === 'object') {
    // Backward compatibility with single-correction payload
    const spanOrig = typeof raw.correction.original === 'string' ? raw.correction.original.trim() : (typeof raw.correction.span_original === 'string' ? raw.correction.span_original.trim() : '')
    const spanCorr = typeof raw.correction.replacement === 'string' ? raw.correction.replacement.trim() : (typeof raw.correction.span_corrected === 'string' ? raw.correction.span_corrected.trim() : '')
    if (spanOrig && spanCorr) {
      errorsList.push({
        span_original: spanOrig,
        span_corrected: spanCorr,
        category: normalizeCategory(raw.correction.category),
        rule: typeof raw.feedback === 'string' ? raw.feedback.trim() : '',
        example_correct: spanCorr,
        example_incorrect: spanOrig,
      })
    }
  }

  // Tahap-2 quality filter (mirrors backend FilterCorrections).
  const kept = errorsList.filter((e) => {
    if (e.likely_stt_error) return false
    if (typeof e.confidence === 'number' && e.confidence < MIN_CORRECTION_CONFIDENCE) return false
    if (e.span_original && sanitizeFrag(e.span_original) === sanitizeFrag(e.span_corrected)) return false
    if (isDuplicateWordCorrection(e.span_original, e.span_corrected)) return false
    return true
  }).slice(0, 2)

  const isIdentical = orig.toLowerCase() === correctedFull.toLowerCase()

  // 2. Validation step:
  // If corrected_full equals original:
  if (isIdentical) {
    // If errors were listed but corrected_full is identical, that's a contradictory / broken correction
    if (kept.length > 0) {
      return null
    }
    return {
      status: 'correct',
      original: orig,
      corrected_full: orig,
      errors: [],
    }
  }

  // Dropped-noise path: model claimed corrections but all were STT/low-quality.
  if (errorsList.length > 0 && kept.length === 0) {
    return {
      status: 'correct',
      original: orig,
      corrected_full: orig,
      errors: [],
    }
  }

  // If status is claimed as 'correct' but text was changed
  if (raw.status === 'correct' && !isIdentical) {
    return {
      status: 'correct',
      original: orig,
      corrected_full: orig,
      errors: [],
    }
  }

  // If errors are listed, verify that corrected_full reflects changes
  if (kept.length > 0) {
    return {
      status: 'corrected',
      original: orig,
      corrected_full: correctedFull,
      errors: kept,
    }
  }

  // If corrected_full is different from original but no errors listed,
  // manufacture a generic error span comparing the two
  return {
    status: 'corrected',
    original: orig,
    corrected_full: correctedFull,
    errors: [
      {
        span_original: orig,
        span_corrected: correctedFull,
        category: 'other',
        rule: typeof raw.feedback === 'string' && raw.feedback ? raw.feedback : 'Rephrased for natural English usage.',
        example_correct: correctedFull,
        example_incorrect: orig,
      },
    ],
  }
}

/**
 * Splits original and corrected strings into segments for inline rendering,
 * ensuring punctuation remains attached to adjacent words without detached spacing.
 */
export function splitFullCorrection(
  original: string,
  correctedFull: string,
  errors: ErrorSpan[]
): {
  originalSegments: { text: string; isError: boolean }[]
  correctedSegments: { text: string; isChanged: boolean }[]
  correctedFull: string
} {
  const origSegments: { text: string; isError: boolean }[] = []
  const corrSegments: { text: string; isChanged: boolean }[] = []

  if (!errors || errors.length === 0) {
    return {
      originalSegments: [{ text: original || '', isError: false }],
      correctedSegments: [{ text: correctedFull || '', isChanged: false }],
      correctedFull: correctedFull || '',
    }
  }

  // Helper to slice a text into matched and unmatched segments by a list of needles
  const segmentString = (
    fullText: string,
    needles: string[],
    flagName: 'isError' | 'isChanged'
  ): { text: string; [key: string]: any }[] => {
    if (!fullText) return [{ text: '', [flagName]: false }]
    if (needles.length === 0) return [{ text: fullText, [flagName]: false }]

    // Locate positions of all needles in fullText
    type MatchSpan = { start: number; end: number; needle: string }
    const matches: MatchSpan[] = []

    for (const needle of needles) {
      if (!needle) continue
      const idx = fullText.indexOf(needle)
      if (idx !== -1) {
        matches.push({ start: idx, end: idx + needle.length, needle })
      } else {
        // Try case-insensitive lookup
        const lowerText = fullText.toLowerCase()
        const lowerNeedle = needle.toLowerCase()
        const lowerIdx = lowerText.indexOf(lowerNeedle)
        if (lowerIdx !== -1) {
          matches.push({ start: lowerIdx, end: lowerIdx + needle.length, needle: fullText.slice(lowerIdx, lowerIdx + needle.length) })
        }
      }
    }

    // Sort by start index
    matches.sort((a, b) => a.start - b.start)

    // Remove overlapping spans (take earliest)
    const nonOverlapping: MatchSpan[] = []
    let lastEnd = 0
    for (const m of matches) {
      if (m.start >= lastEnd) {
        nonOverlapping.push(m)
        lastEnd = m.end
      }
    }

    const result: { text: string; [key: string]: any }[] = []
    let cursor = 0
    for (const m of nonOverlapping) {
      if (m.start > cursor) {
        result.push({ text: fullText.slice(cursor, m.start), [flagName]: false })
      }
      result.push({ text: fullText.slice(m.start, m.end), [flagName]: true })
      cursor = m.end
    }
    if (cursor < fullText.length) {
      result.push({ text: fullText.slice(cursor), [flagName]: false })
    }

    return result.length > 0 ? result : [{ text: fullText, [flagName]: false }]
  }

  const origNeedles = errors.map((e) => e.span_original).filter(Boolean)
  const corrNeedles = errors.map((e) => e.span_corrected).filter(Boolean)

  const rawOrig = segmentString(original, origNeedles, 'isError') as { text: string; isError: boolean }[]
  const rawCorr = segmentString(correctedFull, corrNeedles, 'isChanged') as { text: string; isChanged: boolean }[]

  return {
    originalSegments: rawOrig,
    correctedSegments: rawCorr,
    correctedFull,
  }
}

