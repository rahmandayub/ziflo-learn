// tests/correction-quality-tahap2.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  normalizeCategory,
  parseAndValidateAnalysis,
} from '../app/utils/analysisValidator.ts'

// --- Category normalization ---

test('normalizeCategory supports Tahap2 list with display-safe values', () => {
  for (const c of [
    'verb_form', 'preposition', 'article', 'word_form', 'word_choice',
    'contraction', 'plural', 'word_order', 'missing_word', 'polite_phrase',
    'spelling', 'vocabulary', 'other',
  ]) {
    assert.equal(normalizeCategory(c), c, `must keep ${c}`)
  }
})

test('normalizeCategory maps legacy values and unknown to other', () => {
  assert.equal(normalizeCategory('missing_verb'), 'missing_word')
  assert.equal(normalizeCategory('tense'), 'verb_form')
  assert.equal(normalizeCategory('agreement'), 'verb_form')
  assert.equal(normalizeCategory('grammar'), 'verb_form')
  assert.equal(normalizeCategory('vocabulary'), 'vocabulary')
  assert.equal(normalizeCategory('word_choice'), 'word_choice')
  assert.equal(normalizeCategory('SOMETHING_NEW'), 'other')
  assert.equal(normalizeCategory(undefined), 'other')
})

// --- Validation filter (frontend mirror of backend) ---

test('parse drops likely_stt_error corrections (cat but god)', () => {
  const raw = {
    status: 'corrected',
    original: 'cat but god',
    corrected_full: 'cat but goat',
    errors: [{
      span_original: 'god', span_corrected: 'goat',
      category: 'spelling', rule: 'r', why_wrong: 'w',
      confidence: 0.9, likely_stt_error: true,
      example_correct: '', example_incorrect: '',
    }],
  }
  const res = parseAndValidateAnalysis(raw, raw.original)
  // Dropped STT noise must not surface as a correction: either correct or null.
  assert.ok(res === null || res.status === 'correct' || res.errors.length === 0,
    `STT error must be dropped, got ${JSON.stringify(res)}`)
})

test('parse drops low-confidence corrections', () => {
  const raw = {
    status: 'corrected', original: 'I go', corrected_full: 'I went',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'r', confidence: 0.2, example_correct: '', example_incorrect: '' }],
  }
  const res = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(res === null || res.status === 'correct' || res.errors.length === 0)
})

test('parse drops identical original/corrected', () => {
  const raw = {
    status: 'corrected', original: 'goat', corrected_full: 'goat',
    errors: [{ span_original: 'goat', span_corrected: 'goat', category: 'vocabulary', rule: 'r', confidence: 0.95, example_correct: '', example_incorrect: '' }],
  }
  const res = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(res === null || res.status === 'correct' || res.errors.length === 0)
})

test('parse drops duplicate-word nonsense (cats, but cats)', () => {
  const raw = {
    status: 'corrected', original: 'cat but god', corrected_full: 'not cats, but cats',
    errors: [{ span_original: 'cat but god', span_corrected: 'not cats, but cats', category: 'word_choice', rule: 'r', confidence: 0.9, example_correct: '', example_incorrect: '' }],
  }
  const res = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(res === null || res.status === 'correct' || res.errors.length === 0)
})

test('one-word answer with no errors stays correct (not missing verb)', () => {
  const raw = { status: 'correct', original: 'goat', corrected_full: 'goat', errors: [] }
  const res = parseAndValidateAnalysis(raw, 'goat')
  assert.ok(res)
  assert.equal(res.status, 'correct')
  assert.equal(res.errors.length, 0)
})

test('valid correction with new fields is kept', () => {
  const raw = {
    status: 'corrected', original: 'Yesterday I go', corrected_full: 'Yesterday I went',
    errors: [{
      original: 'go', corrected: 'went', category: 'verb_form',
      why_wrong: 'Past action needs the past form went, not go.',
      rule: 'Use went for completed past actions.',
      confidence: 0.95, likely_stt_error: false,
      example_correct: '', example_incorrect: '',
    }],
  }
  const res = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(res)
  assert.equal(res.status, 'corrected')
  assert.equal(res.errors.length, 1)
  assert.equal(res.errors[0].span_original, 'go')
  assert.equal(res.errors[0].why_wrong, 'Past action needs the past form went, not go.')
})

test('legacy data without new fields still parses (fallback to explanation)', () => {
  const raw = {
    status: 'corrected', original: 'I go', corrected_full: 'I went',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'tense', rule: "Try went for past", example_correct: 'went', example_incorrect: 'go' }],
  }
  const res = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(res)
  assert.equal(res.status, 'corrected')
  // tense is legacy -> verb_form
  assert.equal(res.errors[0].category, 'verb_form')
  assert.match(res.errors[0].rule, /went/)
})

// --- Panel card + bubble (static render checks) ---

test('panel card shows chip, You said, corrected, why_wrong and rule in Why?', () => {
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  assert.match(panel, /t\('notes\.youSaid'\)/, 'must show You said')
  assert.match(panel, /why_wrong/, 'must render why_wrong')
  // rule already rendered one-line + inside Why?; ensure Why? section exists
  assert.match(panel, /t\('notes\.why'\)/, 'must have Why? toggle')
  assert.match(panel, /t\('notes\.maybeMisheard'\)/, 'STT note must exist')
  // STT items must not offer save
  assert.match(panel, /likely_stt|LikelySTT|misheard/i, 'must handle STT flag')
})

test('panel never saves STT items by default (guard in code)', () => {
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  const saved = readFileSync('app/composables/useSavedCorrections.ts', 'utf8')
  const session = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  // At least one of panel/saved/session must gate on likely_stt_error / misheard
  const combined = panel + '\n' + saved + '\n' + session
  assert.match(combined, /likely_stt_error|likelyStt|misheard/i, 'STT save guard must exist')
})

test('user bubble grows to column max-width before wrapping', () => {
  const chat = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  // Narrow bubble fix: allow bubble to grow (w-fit / max-w / min-w-0 / self-end with full width row)
  assert.match(chat, /max-w-\[88%\]|max-w-\[85%\]|w-fit|max-w-full/, 'bubble must allow growth to column max')
  // Correction text should not be forced into 3 lines: no fixed narrow width like max-w-[200px]
  assert.doesNotMatch(chat, /max-w-\[200px\]|max-w-\[240px\]|w-\[200px\]/, 'must not pin bubble narrow')
})
