// Stored corrections survive releases, so their shape must be validated on
// read. A schema change must degrade to "fewer items", never to a render crash
// from an item with missing fields.
import test from 'node:test'
import assert from 'node:assert/strict'

import {
  MAX_SAVED_CORRECTIONS,
  normalizeSavedCorrection,
  normalizeSavedCorrections,
} from '../app/utils/savedCorrectionsStorage.ts'

const valid = {
  id: 'c1',
  original: 'I go',
  corrected: 'I went',
  explanation: 'past tense',
  savedAt: 1234,
}

test('valid items are preserved', () => {
  assert.deepEqual(normalizeSavedCorrection(valid), valid)
})

test('items missing required fields are dropped', () => {
  assert.equal(normalizeSavedCorrection(null), null)
  assert.equal(normalizeSavedCorrection('nope'), null)
  assert.equal(normalizeSavedCorrection({}), null)
  assert.equal(normalizeSavedCorrection({ ...valid, id: '' }), null)
  assert.equal(normalizeSavedCorrection({ ...valid, original: undefined }), null)
  assert.equal(normalizeSavedCorrection({ ...valid, corrected: 42 }), null)
})

test('optional fields are kept only when they have the right type', () => {
  const withOptionals = normalizeSavedCorrection({
    ...valid,
    category: 'verb_form',
    turnId: 7,
    likely_stt_error: true,
    whyWrong: 5,
  })
  assert.equal(withOptionals.category, 'verb_form')
  assert.equal(withOptionals.turnId, 7)
  assert.equal(withOptionals.likely_stt_error, true)
  assert.equal(withOptionals.whyWrong, undefined)
})

test('non-array storage yields no items', () => {
  assert.deepEqual(normalizeSavedCorrections(null), [])
  assert.deepEqual(normalizeSavedCorrections({}), [])
  assert.deepEqual(normalizeSavedCorrections('[]'), [])
})

test('the stored list is capped', () => {
  const many = Array.from({ length: MAX_SAVED_CORRECTIONS + 25 }, (_, i) => ({
    ...valid,
    id: `c${i}`,
  }))
  assert.equal(normalizeSavedCorrections(many).length, MAX_SAVED_CORRECTIONS)
})
