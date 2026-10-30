// tests/learning-feedback-reducer.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('useLiveSession handles learning_feedback message type', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  assert.match(
    code,
    /case\s+['"]learning_feedback['"]:/,
    'useLiveSession must handle learning_feedback message type'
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
})

test('INITIAL_CONVERSATION_MESSAGES does not present mock chat during live conversation', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  // Initial messages ref must start empty or be cleared upon session start
  assert.match(
    code,
    /const messages = ref<ChatMsg\[\]>\(\[\]\)/,
    'messages ref must start empty'
  )
})
