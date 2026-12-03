// A turn with no feedback verdict must never be reported as "Looks good".
//
// The old reducer inferred success from silence: if no tool call arrived, or
// the payload was unusable, or the window closed, the turn resolved to
// feedbackStatus 'good'. That is a false statement about the learner's
// sentence, and it hid a real pipeline failure behind a green tick.
//
// These tests drive the real reducer and assert the opposite: no verdict means
// 'unavailable', which the UI renders as a neutral marker.
import test from 'node:test'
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

function currentSocket() {
  return sockets[sockets.length - 1]
}

function emit(msg) {
  currentSocket().onmessage({ data: JSON.stringify(msg) })
}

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

async function speakTurn(text) {
  if (store.rawStatus.value !== 'listening') {
    currentSocket().onopen?.()
    emit({ type: 'status', status: 'listening', session_id: 'test-session' })
  }
  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turnId = lastTurnStartId()
  emit({ type: 'transcript', speaker: 'user', message: text, turn_id: turnId })
  emit({ type: 'turn_complete', turn_id: turnId })
  const turn = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.ok(turn, 'the transcript opens the user bubble')
  return turn
}

test('no feedback inside the window resolves to unavailable, never good', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('I arrived in the airport at 5.')
  // No learning_feedback frame at all: the tool never fired.
  await sleep(TRANSCRIPT_SETTLE_MS + 200)

  assert.equal(
    turn.feedbackStatus,
    'unavailable',
    'a turn with no verdict must not be marked good'
  )
  assert.notEqual(turn.feedbackStatus, 'good', 'silence is not a pass')
  assert.equal(turn.turnCorrection, undefined, 'no correction card is invented')

  store.endCall()
  await sleep(5)
})

test('an unusable payload resolves to unavailable, not good', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('She is married with a doctor.')
  // Contradictory payload: claims a correction but corrected_full equals the
  // original, which parseAndValidateAnalysis rejects.
  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'corrected',
    original: 'She is married with a doctor.',
    corrected_full: 'She is married with a doctor.',
    errors: [{ span_original: 'with', span_corrected: 'to', category: 'preposition', rule: 'Married to.' }],
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 200)

  assert.equal(
    turn.feedbackStatus,
    'unavailable',
    'a rejected payload must not be reported as a correct sentence'
  )

  store.endCall()
  await sleep(5)
})

test('a real correct verdict still resolves to good', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('Yes.')
  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'correct',
    original: 'Yes.',
    corrected_full: 'Yes.',
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 200)

  assert.equal(turn.feedbackStatus, 'good', 'an explicit correct verdict is still Looks good')

  store.endCall()
  await sleep(5)
})

test('the UI has a neutral chip for unavailable and does not reuse Looks good', () => {
  const chat = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  const i18n = readFileSync('app/utils/i18n.ts', 'utf8')

  assert.match(chat, /feedbackStatus === 'unavailable'/, 'ChatStream renders the unavailable state')
  assert.match(chat, /chat\.feedbackUnavailable/, 'the chip uses its own copy')
  assert.match(i18n, /'chat\.feedbackUnavailable'/, 'the copy is defined')

  // Isolate the unavailable branch: it starts at its own v-else-if and ends at
  // the next one. Slicing on the first 'good' match would land inside the
  // wrapper v-if, which mentions 'good' before 'unavailable' appears.
  const start = chat.indexOf("v-else-if=\"msg.feedbackStatus === 'unavailable'\"")
  assert.ok(start > 0, 'found the unavailable branch')
  const end = chat.indexOf('v-else-if=', start + 10)
  assert.ok(end > start, 'found the end of the unavailable branch')
  const unavailableBlock = chat.slice(start, end)

  assert.doesNotMatch(
    unavailableBlock,
    /emerald/,
    'the unavailable chip must not use success (emerald) colours'
  )
  assert.match(
    unavailableBlock,
    /chat\.feedbackUnavailable/,
    'the neutral chip carries its own label'
  )
})

test('voice turn stays pending past transcript settle while tutor has not finished', async () => {
  await store.startCall()
  await sleep(10)
  currentSocket().onopen?.()
  emit({ type: 'status', status: 'listening', session_id: 'test-session' })

  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turnId = lastTurnStartId()
  emit({ type: 'transcript', speaker: 'user', message: 'Yesterday I go to the park.', turn_id: turnId })
  const turn = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.ok(turn, 'user turn created')

  // Tutor begins speaking before the nonblocking tool call finishes, so no
  // turn_complete has arrived when TRANSCRIPT_SETTLE_MS elapses.
  emit({ type: 'audio', data: 'AA==' })
  await sleep(TRANSCRIPT_SETTLE_MS + 200)

  assert.equal(
    turn.feedbackStatus,
    'pending',
    'must remain pending (not flash unavailable) while tutor reply is still in flight'
  )

  emit({
    type: 'learning_feedback',
    turn_id: turnId,
    status: 'corrected',
    original: 'Yesterday I go to the park.',
    corrected_full: 'Yesterday I went to the park.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past action.' }],
  })
  await sleep(20)

  assert.equal(turn.feedbackStatus, 'corrected', 'late nonblocking feedback applies cleanly')

  store.endCall()
  await sleep(5)
})

test('turn_complete with feedback_pending keeps Checking past settle until recovery lands or fails', async () => {
  await store.startCall()
  await sleep(10)
  currentSocket().onopen?.()
  emit({ type: 'status', status: 'listening', session_id: 'test-session' })

  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turn1Id = lastTurnStartId()
  emit({ type: 'transcript', speaker: 'user', message: 'Yesterday I go to the store.', turn_id: turn1Id })
  emit({ type: 'turn_complete', turn_id: turn1Id, feedback_pending: true })
  const turn1 = store.messages.value.filter((m) => m.role === 'user').at(-1)
  assert.ok(turn1, 'first user turn created')

  await sleep(TRANSCRIPT_SETTLE_MS + 200)
  assert.equal(
    turn1.feedbackStatus,
    'pending',
    'must remain pending (not flash unavailable) while server recovery is in flight'
  )

  emit({
    type: 'learning_feedback',
    turn_id: turn1Id,
    status: 'corrected',
    original: 'Yesterday I go to the store.',
    corrected_full: 'Yesterday I went to the store.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past action.' }],
  })
  await sleep(20)
  assert.equal(turn1.feedbackStatus, 'corrected', 'recovered verdict resolves pending turn to corrected')

  store.isTalking.value = true
  await sleep(5)
  store.isTalking.value = false
  const turn2Id = lastTurnStartId()
  emit({ type: 'transcript', speaker: 'user', message: 'She like coffee.', turn_id: turn2Id })
  emit({ type: 'turn_complete', turn_id: turn2Id, feedback_pending: true })
  const turn2 = store.messages.value.filter((m) => m.role === 'user').at(-1)
  await sleep(TRANSCRIPT_SETTLE_MS + 100)
  assert.equal(turn2.feedbackStatus, 'pending', 'second pending turn stays Checking while retrying')

  emit({ type: 'learning_feedback', turn_id: turn2Id, status: 'unavailable' })
  await sleep(20)
  assert.equal(turn2.feedbackStatus, 'unavailable', 'explicit unavailable resolves failed recovery cleanly')

  store.endCall()
  await sleep(5)
})
