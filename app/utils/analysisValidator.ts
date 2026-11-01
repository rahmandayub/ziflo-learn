export type ErrorCategory =
  | 'verb_form'
  | 'missing_verb'
  | 'article'
  | 'preposition'
  | 'word_order'
  | 'tense'
  | 'agreement'
  | 'word_choice'
  | 'spelling'
  | 'other'

export interface ErrorSpan {
  span_original: string
  span_corrected: string
  category: ErrorCategory
  rule: string
  example_correct: string
  example_incorrect: string
  rule_id_hint?: string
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
  'missing_verb',
  'article',
  'preposition',
  'word_order',
  'tense',
  'agreement',
  'word_choice',
  'spelling',
  'other',
])

export function normalizeCategory(cat?: string): ErrorCategory {
  if (!cat) return 'other'
  const lower = cat.toLowerCase().trim()
  if (VALID_CATEGORIES.has(lower)) {
    return lower as ErrorCategory
  }
  if (lower === 'grammar' || lower === 'verb') return 'verb_form'
  if (lower === 'vocabulary') return 'word_choice'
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

  // Parse errors list
  const errorsList: ErrorSpan[] = []
  if (Array.isArray(raw.errors)) {
    for (const e of raw.errors) {
      if (!e || typeof e !== 'object') continue
      const spanOrig = typeof e.span_original === 'string' ? e.span_original.trim() : ''
      const spanCorr = typeof e.span_corrected === 'string' ? e.span_corrected.trim() : ''
      if (!spanOrig && !spanCorr) continue

      errorsList.push({
        span_original: spanOrig,
        span_corrected: spanCorr,
        category: normalizeCategory(e.category),
        rule: typeof e.rule === 'string' ? e.rule.trim() : (typeof e.feedback === 'string' ? e.feedback.trim() : ''),
        example_correct: typeof e.example_correct === 'string' ? e.example_correct.trim() : '',
        example_incorrect: typeof e.example_incorrect === 'string' ? e.example_incorrect.trim() : '',
        ...(typeof e.rule_id_hint === 'string' && e.rule_id_hint.trim() ? { rule_id_hint: e.rule_id_hint.trim() } : {}),
      })
    }
  } else if (raw.correction && typeof raw.correction === 'object') {
    // Backward compatibility with single-correction payload
    const spanOrig = typeof raw.correction.original === 'string' ? raw.correction.original.trim() : ''
    const spanCorr = typeof raw.correction.replacement === 'string' ? raw.correction.replacement.trim() : ''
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

  const isIdentical = orig.toLowerCase() === correctedFull.toLowerCase()

  // 2. Validation step:
  // If corrected_full equals original:
  if (isIdentical) {
    // If errors were listed but corrected_full is identical, that's a contradictory / broken correction
    if (errorsList.length > 0) {
      return null
    }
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
  if (errorsList.length > 0) {
    return {
      status: 'corrected',
      original: orig,
      corrected_full: correctedFull,
      errors: errorsList,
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

