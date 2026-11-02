// Cross-cutting conversation scenarios (item 3).
//
// These drive the real composable through its message handler with a fake
// socket, so they exercise ordering and timing rather than source patterns:
//   a) barge-in while a tool call is still pending
//   b) two short turns in a row
//   c) typing while a voice correction is still pending
//   d) a dropped connection moving the UI to Reconnecting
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

/** One voice turn; returns the user bubble and its turn id. */
async function voiceTurn(text) {
  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turnId = lastTurnStartId()
  emit({ type: 'transcript', speaker: 'user', message: text, turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  return { turnId, msg: store.messages.value.filter((m) => m.role === 'user').at(-1) }
}

// --- (a) barge-in while the tool call is still pending ---------------------

test('barging in while a correction is pending keeps both turns intact', async () => {
  await goLive()

  const first = await voiceTurn('Can I using a card?')
  await settle()

  // The tool call has not arrived yet; the learner interrupts Kai and speaks.
  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const secondId = lastTurnStartId()
  emit({ type: 'interrupted' })
  emit({ type: 'transcript', speaker: 'user', message: 'I buy a ticket.', turn_id: secondId })

  // Now the late correction for the FIRST turn arrives.
  emit({
    type: 'learning_feedback',
    turn_id: first.turnId,
    status: 'corrected',
    original: 'Can I using a card?',
    corrected_full: 'Can I use a card?',
    errors: [{ span_original: 'using', span_corrected: 'use', category: 'verb_form', rule: 'Base verb after can.' }],
  })
  await sleep(20)

  const second = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.ok(first.msg.turnCorrection, 'the interrupted-over turn still gets its correction')
  assert.equal(second.turnCorrection, undefined, 'the interrupting turn does not inherit it')
  assert.equal(second.text, 'I buy a ticket.', 'the second turn keeps its own words')

  store.endCall()
  await sleep(5)
})

// --- (b) two short turns in a row -----------------------------------------

test('two short turns in a row stay separate, each with its own verdict', async () => {
  await goLive()

  const a = await voiceTurn('Yes.')
  await settle()
  emit({ type: 'learning_feedback', turn_id: a.turnId, status: 'correct', original: 'Yes.', corrected_full: 'Yes.' })
  await sleep(20)

  const b = await voiceTurn('I go there.')
  await settle()
  emit({
    type: 'learning_feedback',
    turn_id: b.turnId,
    status: 'corrected',
    original: 'I go there.',
    corrected_full: 'I went there.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past action.' }],
  })
  await sleep(20)

  assert.notEqual(a.msg.id, b.msg.id, 'short turns are not merged')
  assert.equal(a.msg.feedbackStatus, 'good', 'the clean turn keeps Looks good')
  assert.equal(a.msg.turnCorrection, undefined, 'the clean turn has no card')
  assert.equal(b.msg.feedbackStatus, 'corrected', 'the second turn is corrected')
  assert.equal(b.msg.turnCorrection.turnId, b.turnId)

  store.endCall()
  await sleep(5)
})

// --- (c) typing while a voice correction is pending -----------------------

test('typing while a voice correction is pending does not steal it', async () => {
  await goLive()

  const voice = await voiceTurn('Yesterday I go to the mall.')
  // Deliberately do NOT let the transcript settle: the tool call is still out.

  store.sendText('Can I pay by card?')
  await sleep(10)

  const typed = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.equal(typed.text, 'Can I pay by card?', 'the typed turn is its own bubble')
  assert.notEqual(typed.turnId, voice.turnId, 'the typed turn has its own id')

  // The voice correction lands after the typed turn was created.
  emit({
    type: 'learning_feedback',
    turn_id: voice.turnId,
    status: 'corrected',
    original: 'Yesterday I go to the mall.',
    corrected_full: 'Yesterday I went to the mall.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past action.' }],
  })
  await settle()

  assert.ok(voice.msg.turnCorrection, 'the correction stays on the voice turn')
  assert.equal(voice.msg.turnCorrection.turnId, voice.turnId)
  assert.equal(typed.turnCorrection, undefined, 'the typed turn is untouched')
  assert.equal(typed.text, 'Can I pay by card?', 'the typed text is not rewritten')

  store.endCall()
  await sleep(5)
})

// --- (d) connection drop -> Reconnecting ----------------------------------

test('a dropped connection moves the header to Reconnecting, not Listening', async () => {
  await goLive()
  assert.equal(store.phase.value, 'ready', 'a live session is Ready before any turn')

  emit({ type: 'status', status: 'reconnecting', message: 'Reconnecting to Kai...' })
  await sleep(10)

  assert.equal(store.phase.value, 'reconnecting', 'the phase follows the server')
  assert.match(store.phaseLabel.value, /Reconnecting/, 'the header says Reconnecting')

  // Resuming returns to Ready, and a resumed turn still works.
  emit({ type: 'status', status: 'listening', session_id: 'test' })
  await sleep(10)
  assert.equal(store.phase.value, 'ready', 'a successful resume returns to Ready')

  // A fatal error is its own phase, never a silent Ready.
  emit({ type: 'error', code: 'session_lost', message: 'Lost connection to Kai.' })
  await sleep(10)
  assert.equal(store.phase.value, 'error', 'a fatal drop surfaces an error phase')

  store.endCall()
  await sleep(5)
})
