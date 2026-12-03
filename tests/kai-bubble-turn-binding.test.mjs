// Kai bubbles are bound to one turnId: a turn's answer must not split into
// several bubbles when generation continues after turn_complete, when an
// interruption cuts in mid-turn, or when a tool call lands mid-turn.
//
// These drive the real composable through its message handler with a fake
// socket, so they exercise ordering rather than source patterns.
import test, { afterEach } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'
import { installBrowserStubs } from './helpers/browser-stubs.mjs'

registerNuxtResolver()
const restoreBrowser = installBrowserStubs()

const sockets = []
class FakeWebSocket {
  static OPEN = 1
  constructor() {
    this.readyState = 1
    this.sent = []
    sockets.push(this)
  }
  send(payload) {
    this.sent.push(payload)
  }
  close() {
    this.readyState = 3
  }
}
globalThis.WebSocket = FakeWebSocket

const { useLiveSession } = await import('../app/composables/useLiveSession.ts')
const { TRANSCRIPT_SETTLE_MS } = await import('../app/utils/correctionLimits.ts')

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
test.after(() => restoreBrowser())

const store = useLiveSession()
// Clean even when an assertion throws, so one failing replay cannot leak
// bubbles into the next test's count.
afterEach(async () => {
  await reset()
})
const socket = () => sockets[sockets.length - 1]
const emit = (msg) => socket().onmessage({ data: JSON.stringify(msg) })
const settle = () => sleep(TRANSCRIPT_SETTLE_MS + 150)
const kaiBubbles = () => store.messages.value.filter((m) => m.role === 'tutor' && !m.hidden)

function lastTurnStartId() {
  const sent = socket().sent
  for (let i = sent.length - 1; i >= 0; i--) {
    if (typeof sent[i] !== 'string') continue
    try {
      const f = JSON.parse(sent[i])
      if (f.type === 'turn_start') return f.turn_id
    } catch {}
  }
  throw new Error('no turn_start sent')
}

async function goLive() {
  await store.startCall()
  await sleep(10)
  socket().onopen?.()
  emit({ type: 'status', status: 'listening', session_id: 'test' })
}

async function reset() {
  store.endCall()
  await sleep(5)
  store.clearMessages()
  await sleep(5)
}

/** One voice turn; returns the turn id. Kai's answer is emitted by the caller. */
async function voiceTurn(text) {
  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turnId = lastTurnStartId()
  emit({ type: 'transcript', speaker: 'user', message: text, turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  return turnId
}

// --- 1. audio -> interrupted -> new audio -> turnComplete --------------------

test('interruption mid-turn then restart stays in one Kai bubble', async () => {
  await goLive()
  const turnId = await voiceTurn('How long should I wait?')

  const before = kaiBubbles().length
  emit({ type: 'audio', data: 'AA==' })
  emit({ type: 'transcript', speaker: 'kai', message: 'You should wait about ', turn_id: turnId })
  emit({ type: 'transcript', speaker: 'kai', message: 'ten minutes.', turn_id: turnId })
  // False barge-in (echo): Gemini flags interruption, then Kai restarts.
  emit({ type: 'interrupted' })
  emit({ type: 'audio', data: 'AA==' })
  emit({ type: 'transcript', speaker: 'kai', message: 'Sorry about that! Ten minutes.', turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  await sleep(20)

  const after = kaiBubbles()
  assert.equal(after.length - before, 1, `one turn must render one Kai bubble, got ${after.length - before}`)
  const bubble = after[after.length - 1]
  assert.match(bubble.text, /ten minutes/, 'the bubble keeps the answer text')
  assert.match(bubble.text, /Sorry about that/, 'the restart continues the same bubble')
  assert.equal(bubble.streaming, false, 'turn_complete finalizes the bubble')
  await reset()
})

// --- 2. tool call mid-turn ---------------------------------------------------

test('a tool call mid-turn does not split the Kai bubble', async () => {
  await goLive()
  const turnId = await voiceTurn('Yesterday I go to the market.')
  await settle()

  const before = kaiBubbles().length
  emit({ type: 'transcript', speaker: 'kai', message: 'Nice! What did you ', turn_id: turnId })
  emit({
    type: 'learning_feedback',
    turn_id: turnId,
    status: 'corrected',
    original: 'Yesterday I go to the market.',
    corrected_full: 'Yesterday I went to the market.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past action takes went.' }],
  })
  await sleep(20)
  emit({ type: 'transcript', speaker: 'kai', message: 'buy there?', turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  await sleep(20)

  const after = kaiBubbles()
  assert.equal(after.length - before, 1, `tool call must not split the bubble, got ${after.length - before}`)
  const userMsg = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.equal(userMsg?.feedbackStatus, 'corrected', 'the correction still lands on the user turn')
  await reset()
})

// --- 3. late text + duplicate turn_complete -----------------------------------

test('late same-turn text and a duplicate turn_complete do not duplicate bubbles', async () => {
  await goLive()
  const turnId = await voiceTurn('Can I using a card?')

  const before = kaiBubbles().length
  emit({ type: 'transcript', speaker: 'kai', message: 'Of course you can!', turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  // Same turn keeps generating after the first turn_complete (SILENT path).
  emit({ type: 'transcript', speaker: 'kai', message: ' Anything else?', turn_id: turnId })
  // Provider repeats turnComplete for the same turn id.
  emit({ type: 'turn_complete', turn_id: turnId })
  await sleep(20)

  const after = kaiBubbles()
  assert.equal(after.length - before, 1, `duplicate turn_complete must not duplicate bubbles, got ${after.length - before}`)
  assert.match(after[after.length - 1].text, /Anything else/, 'late same-turn text appends to the same bubble')
  await reset()
})

// --- 4. two real turns stay separate -----------------------------------------

test('two user turns still render two Kai bubbles', async () => {
  await goLive()
  const firstId = await voiceTurn('I like coffee.')
  emit({ type: 'transcript', speaker: 'kai', message: 'Great! Black or with milk?', turn_id: firstId })
  emit({ type: 'turn_complete', turn_id: firstId })

  const secondId = await voiceTurn('Black, please.')
  assert.notEqual(secondId, firstId, 'the second turn mints a new id')
  emit({ type: 'transcript', speaker: 'kai', message: 'Perfect choice.', turn_id: secondId })
  emit({ type: 'turn_complete', turn_id: secondId })
  await sleep(20)

  const kai = kaiBubbles()
  assert.equal(kai.length, 2, `two turns must render two bubbles, got ${kai.length}`)
  assert.match(kai[0].text, /Black or with milk/, 'first answer keeps its text')
  assert.match(kai[1].text, /Perfect choice/, 'second answer keeps its text')
  await reset()
})

// --- 4b. out-of-order frames across two turns --------------------------------

test('out-of-order frames stay bound to their own turnId', async () => {
  await goLive()
  const firstId = await voiceTurn('I like coffee.')
  emit({ type: 'transcript', speaker: 'kai', message: 'Great! Black or ', turn_id: firstId })

  // Second user turn starts before the first answer finished.
  const secondId = await voiceTurn('Black, please.')
  assert.notEqual(secondId, firstId, 'the second turn mints a new id')
  emit({ type: 'transcript', speaker: 'kai', message: 'Perfect choice.', turn_id: secondId })

  // Late first-turn text arrives AFTER the second turn's text (out of order).
  emit({ type: 'transcript', speaker: 'kai', message: 'with milk?', turn_id: firstId })
  emit({ type: 'turn_complete', turn_id: firstId })
  emit({ type: 'turn_complete', turn_id: secondId })
  await sleep(20)

  const kai = kaiBubbles()
  assert.equal(kai.length, 2, `two turns must render two bubbles, got ${kai.length}`)
  assert.equal(kai[0].turnId, firstId, 'the first bubble belongs to the first turn')
  assert.equal(kai[1].turnId, secondId, 'the second bubble belongs to the second turn')
  assert.match(kai[0].text, /with milk/, 'late first-turn text lands in the first bubble')
  assert.doesNotMatch(kai[1].text, /with milk/, 'late first-turn text never leaks into the second bubble')
  await reset()
})

// --- 5. mic path: echo cancellation stays on ----------------------------------

test('mic requests echo cancellation, noise suppression and auto gain control', () => {
  const src = readFileSync('app/composables/useAudioRecorder.ts', 'utf8')
  for (const flag of ['echoCancellation: true', 'noiseSuppression: true', 'autoGainControl: true']) {
    assert.ok(src.includes(flag), `getUserMedia must request ${flag}`)
  }
})
