// Turn-bound corrections (P0).
//
// The bug being pinned: a correction arrives after Kai already replied, and the
// UI attaches it to whichever user bubble is newest. These tests fix the rules
// as pure functions: a correction belongs to one turnId, only applies to a
// final transcript, and never rewrites what the learner actually said.
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  decideCorrection,
  createTurnCorrection,
  normalizeCorrectionText,
  replaceFirstInsensitive,
  correctionCountLabel,
  categoryOccurrence,
  repeatMarker,
} from '../app/utils/correctionStore.ts'
import { CORRECTION_WINDOW_MS } from '../app/utils/correctionLimits.ts'
import { parseAndValidateAnalysis } from '../app/utils/analysisValidator.ts'

const corrected = (original, correctedFull, errors) => ({
  status: 'corrected',
  original,
  corrected_full: correctedFull,
  errors,
})

const goSpan = {
  span_original: 'go',
  span_corrected: 'went',
  category: 'verb_form',
  rule: 'Use the past form for finished actions.',
  why_wrong: 'Yesterday is past, so the verb must be past too.',
  example_correct: 'Yesterday I went to the market.',
  example_incorrect: 'Yesterday I go to the market.',
}

test('correction applies to its own turn when the transcript is final', () => {
  const decision = decideCorrection({
    analysis: corrected('Yesterday I go to the market.', 'Yesterday I went to the market.', [goSpan]),
    finalText: 'Yesterday I go to the market.',
    isFinal: true,
  })
  assert.equal(decision.action, 'apply')
  assert.equal(decision.reason, 'exact')
  assert.equal(decision.analysis.corrected_full, 'Yesterday I went to the market.')
})

test('correction is held while the transcript is still moving', () => {
  const decision = decideCorrection({
    analysis: corrected('Can I using', 'Can I use a card?', [
      { span_original: 'using', span_corrected: 'use', category: 'verb_form', rule: 'r' },
    ]),
    finalText: 'Can I using',
    isFinal: false,
  })
  assert.equal(decision.action, 'hold')
  assert.equal(decision.reason, 'not-final')
})

test('an early tool call against a partial transcript is re-anchored onto the final sentence', () => {
  // The tool fired while ASR had only streamed "Can I using"; by the time the
  // transcript settles the learner's full sentence is on screen.
  const analysis = corrected('Can I using', 'Can I use a card?', [
    { span_original: 'using', span_corrected: 'use', category: 'verb_form', rule: 'Use the base verb after can.' },
  ])
  const decision = decideCorrection({
    analysis,
    finalText: 'Can I using a card?',
    isFinal: true,
  })
  assert.equal(decision.action, 'apply')
  assert.equal(decision.reason, 'reanchored')
  // The learner's own words survive; the model's short fragment does not win.
  assert.equal(decision.analysis.original, 'Can I using a card?')
  assert.equal(decision.analysis.corrected_full, 'Can I use a card?')
})

test('a model sentence that completes a truncated ASR stream is adopted whole', () => {
  // ASR stopped at "Can I"; the model transcribed the rest of the utterance.
  const analysis = corrected('Can I use a card?', 'Can I use a card?', [])
  const decision = decideCorrection({
    analysis: {
      status: 'corrected',
      original: 'Can I use a card?',
      corrected_full: 'Can I use a card?',
      errors: [{ span_original: 'using', span_corrected: 'use', category: 'verb_form', rule: 'r' }],
    },
    finalText: 'Can I',
    isFinal: true,
  })
  assert.equal(decision.action, 'apply')
  assert.equal(decision.reason, 'extended')
  assert.equal(decision.analysis.original, 'Can I use a card?')
  assert.equal(analysis.original, 'Can I use a card?')
})

test('a paraphrase of the transcript is re-anchored onto the learner words', () => {
  const analysis = corrected('I go market yesterday', 'Yesterday I went to the market.', [
    { span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'r' },
  ])
  const decision = decideCorrection({
    analysis,
    finalText: 'I go to the market yesterday.',
    isFinal: true,
  })
  assert.equal(decision.action, 'apply')
  assert.equal(decision.reason, 'reanchored')
  assert.equal(decision.analysis.original, 'I go to the market yesterday.')
  assert.equal(decision.analysis.corrected_full, 'I went to the market yesterday.')
})

test('a correction whose spans are absent from the final transcript is dropped', () => {
  const decision = decideCorrection({
    analysis: corrected('I has two cat', 'I have two cats', [
      { span_original: 'has', span_corrected: 'have', category: 'verb_form', rule: 'r' },
    ]),
    finalText: 'The weather is nice today.',
    isFinal: true,
  })
  assert.equal(decision.action, 'drop')
  assert.equal(decision.reason, 'no-matching-span')
})

test('empty transcript never receives a correction', () => {
  const decision = decideCorrection({
    analysis: corrected('go', 'went', [goSpan]),
    finalText: '   ',
    isFinal: true,
  })
  assert.equal(decision.action, 'drop')
  assert.equal(decision.reason, 'empty-transcript')
})

test('a "correct" verdict is not a correction', () => {
  const decision = decideCorrection({
    analysis: { status: 'correct', original: 'Nice day', corrected_full: 'Nice day', errors: [] },
    finalText: 'Nice day',
    isFinal: true,
  })
  assert.equal(decision.action, 'drop')
})

test('stored correction carries the full structure required by the UI', () => {
  const analysis = parseAndValidateAnalysis(
    {
      status: 'corrected',
      original: 'Yesterday I go to the market.',
      corrected_full: 'Yesterday I went to the market.',
      errors: [goSpan],
    },
    'Yesterday I go to the market.'
  )
  assert.ok(analysis)
  const c = createTurnCorrection({ turnId: 7, analysis, timestamp: 1000, saved: false })
  assert.equal(c.id, 'c_7_1000')
  assert.equal(c.turnId, 7)
  assert.equal(c.timestamp, 1000)
  assert.equal(c.originalText, 'Yesterday I go to the market.')
  assert.equal(c.correctedText, 'Yesterday I went to the market.')
  assert.equal(c.errorSpans.length, 1)
  assert.equal(c.category, 'verb_form')
  assert.match(c.shortExplanation, /past/)
  assert.match(c.longExplanation, /past/)
  assert.equal(c.saved, false)
})

test('one correction per turn: the id is derived from turnId and time', () => {
  const a = createTurnCorrection({
    turnId: 3,
    analysis: corrected('go', 'went', [goSpan]),
    timestamp: 42,
  })
  const b = createTurnCorrection({
    turnId: 4,
    analysis: corrected('go', 'went', [goSpan]),
    timestamp: 42,
  })
  assert.notEqual(a.id, b.id, 'different turns must not collide')
})

test('normalization ignores case, punctuation and spacing', () => {
  assert.equal(
    normalizeCorrectionText('  Can I USE a card? '),
    normalizeCorrectionText('can i use a card')
  )
})

test('replacement is case-insensitive and touches only the first match', () => {
  assert.equal(replaceFirstInsensitive('Go home, then go out.', 'go', 'went'), 'went home, then go out.')
})

test('chip label reads naturally for zero, one and many', () => {
  assert.equal(correctionCountLabel(0), '')
  assert.equal(correctionCountLabel(1), '1 correction')
  assert.equal(correctionCountLabel(2), '2 corrections')
})

test('repeat marker counts the same category across the session', () => {
  const first = createTurnCorrection({ turnId: 1, analysis: corrected('a', 'b', [goSpan]) })
  const second = createTurnCorrection({ turnId: 2, analysis: corrected('c', 'd', [goSpan]) })
  assert.equal(categoryOccurrence([first], 'verb_form'), 1)
  assert.equal(repeatMarker(1, 'Verb Form'), null, 'first mistake gets no marker')
  assert.equal(categoryOccurrence([first, second], 'verb_form'), 2)
  assert.match(repeatMarker(2, 'Verb Form'), /2nd time/)
  assert.match(repeatMarker(3, 'Verb Form'), /3rd time/)
})

test('correction window is bounded so the spinner cannot run forever', () => {
  assert.ok(CORRECTION_WINDOW_MS > 0 && CORRECTION_WINDOW_MS <= 30_000)
})
