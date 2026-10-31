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

test('TopNav display reads ONLY useScreenState (no legacy status branches)', () => {
  const top = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  // Passing props into useScreenState via toRef is the single allowed legacy touch-point.
  const withoutToRef = top
    .split('\n')
    .filter((l) => !l.includes('toRef(props'))
    .join('\n')
  assert.doesNotMatch(
    withoutToRef,
    /props\.(status|conversationState)\s*===/,
    'TopNav must not branch on legacy status/conversationState for display outside useScreenState'
  )
})

test('PTT idle with backend listening shows Ready + gray (not Listening)', async () => {
  const { getScreenState, getStatusMeta } = await import('../app/composables/useScreenState.ts')
  // Session open, waiting for user, mic NOT pressed.
  const state = getScreenState('listening', 'listening', false)
  assert.equal(state, 'idle', 'backend listening without mic capture must be idle')
  const meta = getStatusMeta(state, 'Kai', 'listening')
  assert.equal(meta.label, 'Ready', 'idle header label must be Ready')
  assert.equal(meta.dot, 'bg-ink-muted', 'idle dot must be neutral gray')
})

test('pressTalk moves header to Listening + red recording', async () => {
  const { getScreenState, getStatusMeta } = await import('../app/composables/useScreenState.ts')
  const state = getScreenState('listening', 'listening', true)
  assert.equal(state, 'recording', 'pressTalk (isTalking) must yield recording')
  const meta = getStatusMeta(state, 'Kai', 'listening')
  assert.equal(meta.label, 'Listening…', 'recording label must be Listening…')
  assert.match(meta.dot, /rose-600/, 'recording dot must be pulsing red')
  assert.match(meta.dot, /animate-pulse/, 'recording dot must pulse')
})

test('releaseTalk into thinking shows Thinking (not Listening)', async () => {
  const { getScreenState, getStatusMeta } = await import('../app/composables/useScreenState.ts')
  // Mic released, turn sent, waiting on AI.
  const state = getScreenState('thinking', 'listening', false)
  assert.equal(state, 'processing', 'thinking must yield processing')
  const meta = getStatusMeta(state, 'Kai', 'thinking')
  assert.equal(meta.label, 'Thinking…', 'processing label must be Thinking…')
})

test('header never shows Listening unless recording', async () => {
  const { getStatusMeta } = await import('../app/composables/useScreenState.ts')
  const states = ['idle', 'feedback', 'processing', 'speaking']
  for (const s of states) {
    const meta = getStatusMeta(s, 'Kai', s === 'idle' ? 'listening' : s)
    assert.notEqual(meta.label, 'Listening…', `state ${s} must never label Listening…`)
  }
})
