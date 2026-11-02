// tests/feedback-enhancement-v2.test.mjs
//
// Layer 2 of the feedback payload: naturalness, register and alternatives.
// The contract these tests pin:
//   - a v1 payload produces no enhancement at all (nothing changes for old servers)
//   - a v2 payload attaches to a GRAMMATICAL sentence, not only a corrected one
//   - malformed alternatives are dropped, and the list is capped at 3
//   - an empty/meaningless block is treated as absent, never as an empty card
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  parseEnhancement,
  shouldShowEnhancement,
  parseAndValidateAnalysis,
} from '../app/utils/analysisValidator.ts'

test('v1 payload yields no enhancement (old servers unchanged)', () => {
  const v1 = {
    status: 'corrected',
    original: 'Yesterday I go to the market.',
    corrected_full: 'Yesterday I went to the market.',
    errors: [{ original: 'go', corrected: 'went', category: 'verb_form', rule: 'Use past tense.' }],
  }
  assert.equal(parseEnhancement(v1), undefined)
  assert.equal(shouldShowEnhancement(parseEnhancement(v1)), false)
})

test('v2 enhancement attaches to a grammatical sentence', () => {
  const v2 = {
    status: 'correct',
    original: 'Give me the menu.',
    naturalness: { score: 3, assessment: 'slightly_stiff', issue: 'Blunt for a service setting.' },
    register: { detected: 'blunt', expected: 'polite', match: false },
    alternatives: [
      { register: 'polite', text: 'Could I see the menu, please?', when_to_use: 'Ordering at a restaurant.', why_better: 'Adds a softener and a question form.' },
      { register: 'casual', text: 'Can I see the menu?', when_to_use: 'A relaxed cafe.' },
    ],
    praise: 'Clear and direct — easy to understand.',
    priority_item: 'Use a polite question form when talking to staff.',
  }
  const e = parseEnhancement(v2)
  assert.ok(e)
  assert.equal(e.naturalnessScore, 3)
  assert.equal(e.registerMatch, false)
  assert.equal(e.detectedRegister, 'blunt')
  assert.equal(e.expectedRegister, 'polite')
  assert.equal(e.alternatives.length, 2)
  assert.equal(e.alternatives[0].register, 'polite')
  assert.equal(e.alternatives[0].when_to_use, 'Ordering at a restaurant.')
  assert.equal(e.praise, 'Clear and direct — easy to understand.')
  assert.equal(e.priorityItem, 'Use a polite question form when talking to staff.')
  assert.equal(shouldShowEnhancement(e), true)
})

test('alternatives with unknown register or empty text are dropped', () => {
  const e = parseEnhancement({
    naturalness: { score: 4, assessment: 'natural' },
    register: { detected: 'neutral', expected: 'neutral', match: true },
    alternatives: [
      { register: 'sarcastic', text: 'Great idea, sure.' }, // unknown register
      { register: 'polite', text: '   ' },                  // empty text
      { text: 'No register given.' },                        // missing register
      { register: 'formal', text: 'I would appreciate the menu.' },
    ],
  })
  assert.ok(e)
  assert.equal(e.alternatives.length, 1)
  assert.equal(e.alternatives[0].register, 'formal')
})

test('alternatives are capped at three', () => {
  const e = parseEnhancement({
    naturalness: { score: 2, assessment: 'unnatural' },
    alternatives: [
      { register: 'casual', text: 'A' },
      { register: 'neutral', text: 'B' },
      { register: 'polite', text: 'C' },
      { register: 'formal', text: 'D' },
    ],
  })
  assert.ok(e)
  assert.equal(e.alternatives.length, 3)
})

test('naturalness score is clamped to 0..5', () => {
  // Praise makes the block actionable, so the score survives to be clamped.
  assert.equal(parseEnhancement({ naturalness: { score: 9 }, praise: 'Nice.' }).naturalnessScore, 5)
  assert.equal(parseEnhancement({ naturalness: { score: -2 }, praise: 'Nice.' }).naturalnessScore, 0)
})

test('a block with nothing actionable is treated as absent', () => {
  // Score and register only, no alternatives, no praise, register matches:
  // there is nothing for the learner to act on, so no card.
  const e = parseEnhancement({
    naturalness: { score: 5, assessment: 'natural' },
    register: { detected: 'neutral', expected: 'neutral', match: true },
    alternatives: [],
  })
  assert.equal(e, undefined)
})

test('a register mismatch with no alternative still surfaces (as a note)', () => {
  // The model may judge the register wrong without offering a rewrite; that is
  // still worth telling the learner, so the block is kept.
  const e = parseEnhancement({
    register: { detected: 'blunt', expected: 'formal', match: false },
    alternatives: [],
  })
  assert.ok(e)
  assert.equal(e.registerMatch, false)
  // But it must not render an empty "alternatives" card.
  assert.equal(shouldShowEnhancement(e), false)
})

test('help requests never get an enhancement card', () => {
  const e = parseEnhancement({
    alternatives: [{ register: 'polite', text: 'Could you repeat that?' }],
  })
  assert.equal(shouldShowEnhancement(e, { isMeta: true }), false)
})

test('enhancement and correction coexist on the same turn', () => {
  // "I want to discuss about my salary" is both wrong (preposition) and stiff.
  const payload = {
    status: 'corrected',
    original: 'I want to discuss about my salary.',
    corrected_full: 'I want to discuss my salary.',
    errors: [{ original: 'about', corrected: '', category: 'preposition', rule: 'Discuss takes no preposition.' }],
    naturalness: { score: 3, assessment: 'slightly_stiff' },
    register: { detected: 'neutral', expected: 'formal', match: false },
    alternatives: [{ register: 'formal', text: "I'd like to discuss my salary expectations." }],
  }
  const analysis = parseAndValidateAnalysis(payload, payload.original)
  const e = parseEnhancement(payload)
  assert.equal(analysis.status, 'corrected')
  assert.equal(analysis.errors.length, 1)
  assert.ok(e)
  assert.equal(e.alternatives.length, 1)
  assert.equal(shouldShowEnhancement(e), true)
})

test('a correct v2 sentence with no alternatives stays a clean "good" turn', () => {
  const payload = {
    status: 'correct',
    original: 'I went to the market yesterday.',
    naturalness: { score: 5, assessment: 'natural' },
    register: { detected: 'casual', expected: 'casual', match: true },
    alternatives: [],
    praise: 'Natural and clear.',
  }
  const analysis = parseAndValidateAnalysis(payload, payload.original)
  assert.equal(analysis.status, 'correct')
  const e = parseEnhancement(payload)
  // Praise alone is not a "better way" card.
  assert.equal(shouldShowEnhancement(e), false)
  assert.equal(e.praise, 'Natural and clear.')
})
