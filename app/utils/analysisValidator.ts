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
  if (!cat) return 'Grammar'
  const norm = normalizeCategory(cat)
  return CATEGORY_LABELS[norm] ?? 'Grammar'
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

/**
 * Reports a correction whose only effect is removing a word the speaker
 * repeated ("the the" -> "the").
 *
 * A repetition is a disfluency, not a grammar error. The prompt says not to
 * flag fillers and repetitions, but the model does it anyway: measured on the
 * hard corpus, "Um I would like to uhm ask about the the refund policy please."
 * came back as a correction of "the the" -> "the", which was the only false
 * positive in the 51-item adversarial set.
 *
 * Mirrors gemini.IsStutterCorrection on the backend. The duplicate-word check
 * above does not catch this: it looks for a repeated word in the *corrected*
 * text, while here the repetition is in the original and the edit removes it.
 */
export function isStutterCorrection(original: string, corrected: string): boolean {
  const wordTokens = (s: string) => (s || '').toLowerCase().split(/[^a-z]+/).filter(Boolean)
  const origTokens = wordTokens(original)
  const corrTokens = wordTokens(corrected)
  if (!origTokens.length || !corrTokens.length) return false
  if (origTokens.length !== corrTokens.length + 1) return false

  let repeated = ''
  for (let i = 1; i < origTokens.length; i++) {
    const token = origTokens[i]
    if (token !== undefined && token === origTokens[i - 1]) {
      repeated = token
      break
    }
  }
  if (!repeated) return false

  for (let i = 0; i < origTokens.length; i++) {
    if (origTokens[i] !== repeated) continue
    const without = [...origTokens.slice(0, i), ...origTokens.slice(i + 1)]
    if (without.length === corrTokens.length && without.every((t, k) => t === corrTokens[k])) {
      return true
    }
  }
  return false
}

export interface TurnAnalysis {
  status: 'correct' | 'corrected' | 'not_applicable'
  original: string
  corrected_full: string
  errors: ErrorSpan[]
}

// ---------------------------------------------------------------------------
// Enhancement layer (feedback profile v2)
//
// Layer 2 answers "would a native speaker say it this way?", so it must be
// able to attach to a sentence that is already grammatical. It is parsed
// independently of the correction: a v1 payload has none of these fields and
// yields undefined, which keeps every existing render path untouched.
// ---------------------------------------------------------------------------

export interface EnhancementAlternative {
  register: 'casual' | 'neutral' | 'polite' | 'formal'
  text: string
  when_to_use?: string
  why_better?: string
  translation_id?: string
}

export interface TurnEnhancement {
  naturalnessScore?: number
  naturalnessLabel?: string
  naturalnessIssue?: string
  detectedRegister?: string
  expectedRegister?: string
  registerMatch?: boolean
  alternatives: EnhancementAlternative[]
  praise?: string
  priorityItem?: string
}

const VALID_REGISTERS = new Set(['casual', 'neutral', 'polite', 'formal'])

/**
 * Parses the v2 enhancement block. Returns undefined when the payload carries
 * no enhancement at all, so callers can treat "absent" and "empty" differently
 * (absent = v1 server, empty = v2 server that found nothing to improve).
 */
export function parseEnhancement(raw: any): TurnEnhancement | undefined {
  if (!raw || typeof raw !== 'object') return undefined

  const hasAny =
    raw.naturalness != null || raw.register != null || raw.alternatives != null || raw.praise != null
  if (!hasAny) return undefined

  const alternatives: EnhancementAlternative[] = []
  if (Array.isArray(raw.alternatives)) {
    for (const a of raw.alternatives) {
      if (!a || typeof a !== 'object') continue
      const text = typeof a.text === 'string' ? a.text.trim() : ''
      if (!text) continue
      const reg = typeof a.register === 'string' ? a.register.toLowerCase().trim() : ''
      if (!VALID_REGISTERS.has(reg)) continue
      alternatives.push({
        register: reg as EnhancementAlternative['register'],
        text,
        ...(typeof a.when_to_use === 'string' && a.when_to_use.trim() ? { when_to_use: a.when_to_use.trim() } : {}),
        ...(typeof a.why_better === 'string' && a.why_better.trim() ? { why_better: a.why_better.trim() } : {}),
        ...(typeof a.translation_id === 'string' && a.translation_id.trim() ? { translation_id: a.translation_id.trim() } : {}),
      })
    }
  }
  // Cap at 3: the prompt asks for at most three registers, and a runaway list
  // is exactly the cognitive-overload failure the cap exists to prevent.
  const capped = alternatives.slice(0, 3)

  const nat = raw.naturalness && typeof raw.naturalness === 'object' ? raw.naturalness : {}
  const reg = raw.register && typeof raw.register === 'object' ? raw.register : {}

  const score = typeof nat.score === 'number' ? nat.score : undefined
  const out: TurnEnhancement = {
    ...(score !== undefined ? { naturalnessScore: Math.max(0, Math.min(5, score)) } : {}),
    ...(typeof nat.assessment === 'string' && nat.assessment.trim() ? { naturalnessLabel: nat.assessment.trim() } : {}),
    ...(typeof nat.issue === 'string' && nat.issue.trim() ? { naturalnessIssue: nat.issue.trim() } : {}),
    ...(typeof reg.detected === 'string' && reg.detected.trim() ? { detectedRegister: reg.detected.trim() } : {}),
    ...(typeof reg.expected === 'string' && reg.expected.trim() ? { expectedRegister: reg.expected.trim() } : {}),
    ...(typeof reg.match === 'boolean' ? { registerMatch: reg.match } : {}),
    alternatives: capped,
    ...(typeof raw.praise === 'string' && raw.praise.trim() ? { praise: raw.praise.trim() } : {}),
    ...(typeof raw.priority_item === 'string' && raw.priority_item.trim() ? { priorityItem: raw.priority_item.trim() } : {}),
  }

  // A block with no alternatives, no register mismatch and no praise carries
  // nothing the learner can act on. A bare score ("4/5") is not feedback: it
  // would render as a number with nothing to do about it.
  const meaningful =
    out.alternatives.length > 0 ||
    out.praise !== undefined ||
    out.registerMatch === false
  return meaningful ? out : undefined
}

/**
 * Whether this turn deserves an enhancement card. Kept as a named function so
 * the rule is testable and reviewable in one place: an alternative must exist,
 * and we never show a "better way" for a help request.
 */
export function shouldShowEnhancement(
  enhancement: TurnEnhancement | undefined,
  opts: { isMeta?: boolean } = {}
): boolean {
  if (!enhancement) return false
  if (opts.isMeta) return false
  return enhancement.alternatives.length > 0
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
    if (isStutterCorrection(e.span_original, e.span_corrected)) return false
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

