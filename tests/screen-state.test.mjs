import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'

test('useScreenState single source of truth exists', () => {
  assert.equal(existsSync('app/composables/useScreenState.ts'), true, 'useScreenState.ts must exist')
  const code = readFileSync('app/composables/useScreenState.ts', 'utf8')
  assert.match(code, /recording/, 'must define recording state')
  assert.match(code, /processing/, 'must define processing state')
  assert.match(code, /speaking/, 'must define speaking state')
  assert.match(code, /feedback|idle/, 'must define idle/feedback states')
  assert.match(code, /isTalking/, 'must map isTalking to recording')
  assert.match(code, /ai_speaking|speaking/, 'must map ai_speaking to speaking')
  assert.match(code, /thinking/, 'must map thinking to processing')
})

test('header and mic agree via screenState (red only when recording)', () => {
  const ss = readFileSync('app/composables/useScreenState.ts', 'utf8')
  // Only recording may use rose/red dot
  const roseCount = (ss.match(/rose-600|bg-red|bg-rose/g) || []).length
  assert.ok(roseCount >= 1, 'recording must use red/rose dot')
  // Ensure listening idle does NOT use red — check TopNav uses screenState
  const top = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  assert.match(top, /useScreenState|screenState/, 'TopNav must consume screenState')
  assert.match(top, /Ready|Listening|Thinking|speaking/, 'TopNav must render agreed labels')
  const input = readFileSync('app/components/chat/InputBar.vue', 'utf8')
  assert.match(input, /screenState|useScreenState/, 'InputBar must consume screenState')
})

test('TopNav red dot only in recording', () => {
  const top = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  // No bare coral/red for listening idle; recording alone gets rose-600
  assert.match(top, /rose-600/, 'TopNav must use rose-600 for recording')
  // Ensure old listening->bg-coral mapping is gone or gated behind recording
  const hasBareListeningCoral = /case 'listening':\s*\n?\s*return 'bg-coral/.test(top)
  assert.equal(hasBareListeningCoral, false, 'listening idle must not use coral/red dot')
})
