// tests/learning-feedback-reducer.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('useLiveSession handles learning_feedback message type and not_applicable status', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  assert.match(
    code,
    /case\s+['"]learning_feedback['"]:/,
    'useLiveSession must handle learning_feedback message type'
  )

  // Must support not_applicable in FeedbackStatus
  assert.match(
    code,
    /FeedbackStatus\s*=\s*['"]pending['"]\s*\|\s*['"]good['"]\s*\|\s*['"]corrected['"]\s*\|\s*['"]not_applicable['"]/,
    'FeedbackStatus must include not_applicable'
  )

  // Must attach to the latest user message
  assert.match(
    code,
    /role\s*===\s*['"]user['"]/,
    'Reducer must locate the latest user bubble'
  )

  // Must unhide voice bubble if hidden
  assert.match(
    code,
    /hidden\s*=\s*false/,
    'Reducer must unhide hidden voice capture when feedback arrives'
  )

  // Must cancel sweeper timer so it is not dropped after TTL
  assert.match(
    code,
    /cancelEmptyVoiceSweeper\(\)/,
    'learning_feedback must cancel empty voice sweeper when feedback arrives'
  )

  // Must validate with parseAndValidateAnalysis
  assert.match(
    code,
    /parseAndValidateAnalysis/,
    'learning_feedback must parse and validate payload'
  )
})

test('startCall initializes empty conversation array instead of mock chat', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  
  // startCall must not seed INITIAL_CONVERSATION_MESSAGES
  assert.doesNotMatch(
    code,
    /messages\.value\s*=\s*INITIAL_CONVERSATION_MESSAGES\.map/,
    'startCall must not seed INITIAL_CONVERSATION_MESSAGES into messages.value'
  )
  assert.match(
    code,
    /const startCall\s*=\s*async\s*\([^)]*\)\s*=>\s*\{[\s\S]*?messages\.value\s*=\s*\[\]/,
    'startCall must reset messages.value to an empty array'
  )
})

test('dropEmptyVoicePlaceholders and armEmptyVoiceSweeper preserve bubbles with feedback or correction', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  assert.match(
    code,
    /const dropEmptyVoicePlaceholders\s*=\s*\(\)\s*=>\s*\{[\s\S]*?!lastMsg\.feedback\s*&&\s*!lastMsg\.correction/,
    'dropEmptyVoicePlaceholders must check that neither feedback nor correction is present before dropping'
  )

  assert.match(
    code,
    /const armEmptyVoiceSweeper\s*=\s*\(placeholderId:\s*number\)\s*=>\s*\{[\s\S]*?!last\.feedback\s*&&\s*!last\.correction/,
    'armEmptyVoiceSweeper must check that neither feedback nor correction is present before popping'
  )
})
