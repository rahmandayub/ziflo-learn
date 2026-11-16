// Typed turns bypass the ASR stream, so their bubble is final the moment it is
// sent — but the verdict still arrives later. Kai's answer is not evidence that
// the learning_feedback frame will never land, so a typed turn must keep
// "Checking…" until the verdict or the bounded window resolves it. Resolving it
// on the first Kai word is what showed "Feedback unavailable" for typed input.
import test from 'node:test'
import assert from 'node:assert/strict'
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
const socket = () => sockets[sockets.length - 1]
const emit = (msg) => socket().onmessage({ data: JSON.stringify(msg) })
const settle = () => sleep(TRANSCRIPT_SETTLE_MS + 150)

async function goLive() {
  await store.startCall()
  await sleep(10)
  socket().onopen?.()
  emit({ type: 'status', status: 'listening', session_id: 'test' })
}

function typedTurn(text) {
  store.sendText(text)
  const msg = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.ok(msg, 'the typed turn opens a user bubble')
  return msg
}

test('a typed turn stays pending while Kai answers before the verdict lands', async () => {
  await goLive()

  const typed = typedTurn('I goes to school yesterday')

  // Kai replies first: the answer transcript reaches the browser before the
  // learning_feedback frame (the tool call is still in flight).
  emit({ type: 'transcript', speaker: 'kai', message: 'Nice, what did you learn?', turn_id: typed.turnId })
  await sleep(20)

  assert.equal(
    typed.feedbackStatus,
    'pending',
    'an answer is not a verdict: the typed turn must keep checking'
  )

  emit({
    type: 'learning_feedback',
    turn_id: typed.turnId,
    status: 'corrected',
    original: 'I goes to school yesterday',
    corrected_full: 'I went to school yesterday',
    errors: [{ span_original: 'goes', span_corrected: 'went', category: 'verb_form', rule: 'Past action.' }],
  })
  await settle()

  assert.equal(typed.feedbackStatus, 'corrected', 'the late verdict still attaches to the typed turn')
  assert.ok(typed.turnCorrection, 'the typed turn gets its correction card')

  store.endCall()
  await sleep(5)
})

test('a typed turn with no verdict resolves at the bounded window, not earlier', async () => {
  await goLive()

  const typed = typedTurn('She go to the market')

  emit({ type: 'transcript', speaker: 'kai', message: 'What did she buy?', turn_id: typed.turnId })
  await settle()

  assert.equal(
    typed.feedbackStatus,
    'pending',
    'the checking window is still open, so the turn cannot be declared unavailable yet'
  )

  store.endCall()
  await sleep(5)
})

test('a meta typed request still resolves immediately on the answer', async () => {
  await goLive()

  const typed = typedTurn("I'm stuck")

  emit({ type: 'transcript', speaker: 'kai', message: 'No problem, try again.', turn_id: typed.turnId })
  await sleep(20)

  assert.equal(typed.feedbackStatus, 'not_applicable', 'meta requests never wait for a verdict')

  store.endCall()
  await sleep(5)
})
