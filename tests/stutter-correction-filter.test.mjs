// A repeated word is a disfluency, not a grammar error.
//
// This was the only false positive in the 51-item hard corpus:
//   "Um I would like to uhm ask about the the refund policy please."
// came back as a correction of "the the" -> "the". The prompt says not to flag
// fillers and repetitions; the client filter now enforces it too, mirroring
// gemini.IsStutterCorrection on the backend.
import test from 'node:test'
import assert from 'node:assert/strict'
import { isStutterCorrection, parseAndValidateAnalysis } from '../app/utils/analysisValidator.ts'

test('stutter corrections are recognised', () => {
  assert.equal(isStutterCorrection('the the', 'the'), true)
  assert.equal(isStutterCorrection('I I think so', 'I think so'), true)
  assert.equal(isStutterCorrection('We we discussed it', 'We discussed it'), true)
})

test('real short edits are not mistaken for stutters', () => {
  assert.equal(isStutterCorrection('I go', 'I went'), false)
  assert.equal(isStutterCorrection('a umbrella', 'an umbrella'), false)
  assert.equal(isStutterCorrection('the cat', 'a cat'), false)
  // Two removals is out of scope for this rule.
  assert.equal(isStutterCorrection('the the the', 'the'), false)
})

test('a stutter-only payload resolves to a clean turn', () => {
  const analysis = parseAndValidateAnalysis(
    {
      status: 'corrected',
      original: 'Um I would like to uhm ask about the the refund policy please.',
      corrected_full: 'Um I would like to uhm ask about the refund policy please.',
      errors: [{ original: 'the the', corrected: 'the', category: 'article' }],
    },
    'Um I would like to uhm ask about the the refund policy please.'
  )
  assert.ok(analysis, 'the payload must not be rejected outright')
  assert.equal(analysis.status, 'correct', 'a stutter-only edit is not a correction')
  assert.equal(analysis.errors.length, 0, 'no error card for a disfluency')
})
