// Two-event delivery for the v2 enhancement layer.
//
// Event 1 (learning_feedback) carries the correction and must arrive at
// correction-only latency. Event 2 (learning_feedback_enhancement) carries the
// register alternatives and may land much later.
//
// The rules these tests pin:
//   - the correction renders before the enhancement exists
//   - an enhancement never attaches to the wrong turn
//   - an orphaned enhancement is dropped, not guessed at
//   - v1 payloads (no enhancement fields) are untouched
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

const ENHANCEMENT = {
  naturalness_score: 3,
  naturalness_label: 'slightly_stiff',
  naturalness_issue: 'Blunt for a service setting.',
  detected_register: 'blunt',
  expected_register: 'polite',
  register_match: false,
  alternatives: [
    { register: 'polite', text: 'Could I see the menu, please?', when_to_use: 'At a restaurant.', why_better: 'Adds a softener.' },
  ],
}

test('the correction renders before the enhancement arrives', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('Give me the menu.')

  // Event 1: correction only, with a pending flag. A clean sentence, so the
  // correction layer resolves to 'good' but a second frame is announced.
  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'correct',
    original: 'Give me the menu.',
    corrected_full: 'Give me the menu.',
    enhancement_pending: true,
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 150)

  assert.equal(turn.feedbackStatus, 'good', 'the correction verdict is available immediately')
  assert.equal(turn.enhancementPending, true, 'the placeholder state is on while event 2 is in flight')
  assert.equal(turn.enhancement, undefined, 'nothing is invented before the second frame')

  // Event 2.
  emit({ type: 'learning_feedback_enhancement', turn_id: turn.turnId, enhancement: ENHANCEMENT })
  await sleep(20)

  assert.ok(turn.enhancement, 'the enhancement attaches after it arrives')
  assert.equal(turn.enhancementPending, false, 'the placeholder is cleared')
  assert.equal(turn.enhancement.alternatives.length, 1)
  assert.equal(turn.feedbackStatus, 'good', 'the correction verdict is unchanged by event 2')

  store.endCall()
  await sleep(5)
})

test('an enhancement attaches to its own turn, never the newest one', async () => {
  await store.startCall()
  await sleep(10)

  const first = await speakTurn('Give me the menu.')
  emit({
    type: 'learning_feedback',
    turn_id: first.turnId,
    status: 'correct',
    original: 'Give me the menu.',
    corrected_full: 'Give me the menu.',
    enhancement_pending: true,
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 150)

  // The learner moves on before the enhancement for the FIRST turn lands.
  const second = await speakTurn('I would like a coffee.')
  emit({
    type: 'learning_feedback',
    turn_id: second.turnId,
    status: 'correct',
    original: 'I would like a coffee.',
    corrected_full: 'I would like a coffee.',
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 150)

  // Late enhancement for the first turn.
  emit({ type: 'learning_feedback_enhancement', turn_id: first.turnId, enhancement: ENHANCEMENT })
  await sleep(20)

  assert.ok(first.enhancement, 'the late enhancement lands on the turn it names')
  assert.equal(second.enhancement, undefined, 'the newer turn does not inherit it')

  store.endCall()
  await sleep(5)
})

test('an enhancement with no turn id is dropped rather than guessed', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('Give me the menu.')
  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'correct',
    original: 'Give me the menu.',
    corrected_full: 'Give me the menu.',
    enhancement_pending: true,
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 150)

  // No turn_id: attaching this to "the newest turn" would be a guess.
  emit({ type: 'learning_feedback_enhancement', enhancement: ENHANCEMENT })
  await sleep(20)

  assert.equal(turn.enhancement, undefined, 'an unaddressable enhancement is not applied')
  assert.equal(turn.enhancementPending, true, 'the placeholder stays; nothing false is shown')

  store.endCall()
  await sleep(5)
})

test('an enhancement for a turn that no longer exists is dropped', async () => {
  await store.startCall()
  await sleep(10)

  // A turn id that was never opened in this session.
  emit({ type: 'learning_feedback_enhancement', turn_id: 99999, enhancement: ENHANCEMENT })
  await sleep(20)

  const leaked = store.messages.value.some((m) => m.enhancement)
  assert.equal(leaked, false, 'an orphaned enhancement must not attach anywhere')

  store.endCall()
  await sleep(5)
})

test('a v1 payload never sets the placeholder or an enhancement', async () => {
  await store.startCall()
  await sleep(10)

  const turn = await speakTurn('Yesterday I go to the market.')
  emit({
    type: 'learning_feedback',
    turn_id: turn.turnId,
    status: 'corrected',
    original: 'Yesterday I go to the market.',
    corrected_full: 'Yesterday I went to the market.',
    errors: [{ span_original: 'go', span_corrected: 'went', category: 'verb_form', rule: 'Past tense.' }],
  })
  await sleep(TRANSCRIPT_SETTLE_MS + 150)

  assert.equal(turn.feedbackStatus, 'corrected')
  assert.equal(turn.enhancementPending, undefined, 'v1 announces no second frame')
  assert.equal(turn.enhancement, undefined, 'v1 carries no enhancement')

  store.endCall()
  await sleep(5)
})

test('the panel renders a placeholder, and it is not a spinner or an error', () => {
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  assert.match(panel, /enhancementPending/, 'the panel knows about the pending state')
  assert.match(panel, /animate-pulse/, 'the placeholder is a skeleton')
  // A spinner here would imply the learner is blocked, which they are not.
  const start = panel.indexOf('msg.enhancementPending')
  assert.ok(start > 0, 'found the placeholder branch')
  // Anchor on the comment that opens the real enhancement block, so the slice
  // cannot stop at the v-if's own hasEnhancement reference.
  const end = panel.indexOf('grouped by register', start)
  assert.ok(end > start, 'found the end of the placeholder branch')
  const placeholder = panel.slice(start, end)
  assert.doesNotMatch(placeholder, /animate-spin/, 'the placeholder must not be a blocking spinner')
  assert.match(placeholder, /aria-hidden="true"/, 'decorative skeleton is hidden from screen readers')
})
