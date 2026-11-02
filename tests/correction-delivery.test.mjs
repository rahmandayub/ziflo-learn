// Turn-bound correction delivery, exercised through the real reducer.
//
// These import the actual composable and drive its message handler with the
// frames the backend sends, so ordering bugs (correction before the final
// transcript, correction after Kai replied, a correction for an older turn)
// are caught as behaviour rather than as source patterns.
import test from 'node:test'
import assert from 'node:assert/strict'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'
import { installBrowserStubs } from './helpers/browser-stubs.mjs'

registerNuxtResolver()
const restoreBrowser = installBrowserStubs()

// Capture the handler the store installs on its socket.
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

function currentSocket() {
  return sockets[sockets.length - 1]
}

function emit(msg) {
  currentSocket().onmessage({ data: JSON.stringify(msg) })
}

/** The turn id the client actually put on the wire (what the server echoes). */
function lastTurnStartId() {
  const sent = currentSocket().sent
  for (let i = sent.length - 1; i >= 0; i--) {
    const frame = sent[i]
    if (typeof frame !== 'string') continue
    try {
      const parsed = JSON.parse(frame)
      if (parsed.type === 'turn_start' && typeof parsed.turn_id === 'number') return parsed.turn_id
    } catch {
      // binary audio chunk
    }
  }
  throw new Error('no turn_start frame was sent')
}

/**
 * Open a turn the way the browser does (press, speak, release) and stream its
 * transcript. The bubble opens on the first transcript word, so the text is
 * what creates it — exactly the case where a cut-off fragment can be painted.
 */
async function speakTurn(text) {
  // The press watcher only opens a turn once the socket is open and the
  // session is live; the server's first status frame is what makes it live.
  if (store.rawStatus.value !== 'listening') {
    currentSocket().onopen?.()
    emit({ type: 'status', status: 'listening', session_id: 'test-session' })
  }
  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turnId = lastTurnStartId()
  // The first transcript word is what paints the user bubble, and it carries
  // the turn id the client opened on press.
  emit({ type: 'transcript', speaker: 'user', message: text, turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  const turn = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.ok(turn, 'the transcript opens the user bubble')
  assert.equal(turn.turnId, turnId, 'the bubble carries the turn id it was created for')
  return turn
}

async function settle() {
  await sleep(TRANSCRIPT_SETTLE_MS + 150)
}

test('a correction that arrives before the final transcript waits, then lands on its turn', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('Can I using')
  const turnId = turn.turnId

  // The tool call arrives while the words are still moving.
  emit({
    type: 'learning_feedback',
    turn_id: turnId,
    status: 'corrected',
    original: 'Can I using',
    corrected_full: 'Can I use a card?',
    errors: [{ span_original: 'using', span_corrected: 'use', category: 'verb_form', rule: 'Use the base verb after can.' }],
  })

  assert.equal(turn.feedbackStatus, 'pending', 'a correction on a moving transcript must be held')
  assert.equal(turn.turnCorrection, undefined, 'nothing is painted early')

  // The rest of the sentence arrives, then the quiet period elapses.
  emit({ type: 'transcript', speaker: 'user', message: 'a card?', turn_id: turnId })
  await settle()

  assert.ok(turn.turnCorrection, 'the held correction is applied once the transcript is final')
  assert.equal(turn.feedbackStatus, 'corrected')
  assert.match(turn.text, /a card\?/, 'the learner words are kept')
  assert.equal(turn.turnCorrection.turnId, turnId)

  store.endCall()
  await sleep(5)
})

test('a late correction annotates the older turn, not the newest bubble', async () => {
  await store.startCall()
  await sleep(10)

  const turn1 = await speakTurn('Yesterday I go to the market.')
  await settle()

  emit({ type: 'transcript', speaker: 'kai', message: 'Oh, fun! What did you buy?' })
  const turn2 = await speakTurn('I buy a card.')
  await settle()

  // The correction for turn 1 arrives after turn 2 already exists.
  emit({
    type: 'learning_feedback',
    turn_id: turn1.turnId,
    status: 'corrected',
    original: 'Yesterday I go to the market.',
    corrected_full: 'Yesterday I went to the market.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past actions take the past form.' }],
  })
  await sleep(20)

  assert.ok(turn1.turnCorrection, 'the correction belongs to turn 1')
  assert.equal(turn2.turnCorrection, undefined, 'turn 2 must not inherit turn 1 correction')
  assert.equal(turn2.text, 'I buy a card.', 'turn 2 keeps its own words')

  store.endCall()
  await sleep(5)
})

test('a correction with no matching span is dropped and never shown', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('The weather is nice today.')
  await settle()

  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'corrected',
    original: 'I has two cat',
    corrected_full: 'I have two cats',
    errors: [{ span_original: 'has', span_corrected: 'have', category: 'verb_form', rule: 'r' }],
  })
  await sleep(20)

  assert.equal(turn.turnCorrection, undefined, 'an unplaceable correction must not be painted')
  assert.notEqual(turn.feedbackStatus, 'pending', 'the spinner must resolve')

  store.endCall()
  await sleep(5)
})

test('a new turn opens its own bubble instead of merging into the previous one', async () => {
  await store.startCall()
  await sleep(10)

  const turn1 = await speakTurn('Yesterday I go to the mall.')
  await settle()
  const turn2 = await speakTurn('I usually pay with my phone.')
  await settle()

  assert.notEqual(turn1.id, turn2.id, 'each turn is its own bubble')
  assert.equal(turn1.text, 'Yesterday I go to the mall.', 'the earlier turn keeps only its own words')
  assert.equal(turn2.text, 'I usually pay with my phone.', 'the later turn keeps only its own words')

  store.endCall()
  await sleep(5)
})

test('a correct turn resolves to Looks good without a correction card', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('Nice to meet you.')
  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'correct',
    original: 'Nice to meet you.',
    corrected_full: 'Nice to meet you.',
  })
  await sleep(20)

  assert.equal(turn.feedbackStatus, 'good')
  assert.equal(turn.turnCorrection, undefined)

  store.endCall()
  await sleep(5)
})
