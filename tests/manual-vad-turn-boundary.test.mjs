// Manual-VAD turn boundaries (auto-VAD disabled): the client owns
// activityStart / activityEnd, so a mid-hold pause must never end a turn.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const session = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')

// ------------------------------------------------------- signal mapping

test('turn_start / turn_complete / turn_cancel are the only turn frames', () => {
  const code = session()

  assert.match(
    code,
    /const sendTurnStart = \(reason: string\) => \{[\s\S]*?ws\.send\(JSON\.stringify\(\{ type: 'turn_start', turn_id: turnSeq \}\)\)/,
    'press must send turn_start'
  )
  assert.match(
    code,
    /ws\.send\(JSON\.stringify\(\{ type: 'turn_complete', turn_id: turnSeq \}\)\)/,
    'release must send turn_complete'
  )
  assert.match(
    code,
    /const cancelOpenTurn = \(reason: string\) => \{[\s\S]*?ws\.send\(JSON\.stringify\(\{ type: 'turn_cancel', turn_id: turnSeq \}\)\)/,
    'an aborted turn must send turn_cancel'
  )
  // audioStreamEnd was the auto-VAD signal and must never be put on the wire.
  assert.doesNotMatch(
    code,
    /audioStreamEnd\s*:/,
    'client must not send audioStreamEnd (comments explaining its absence are fine)'
  )
})

test('press opens the activity exactly once and marks it open', () => {
  const code = session()
  const block = code.slice(code.indexOf('const sendTurnStart'), code.indexOf('const ensureTurnStarted'))

  assert.match(block, /if \(activityOpen\) \{[\s\S]*?return false/, 'duplicate press must be a no-op')
  assert.match(block, /activityOpen = true/, 'a successful start must mark the activity open')
})

test('release clears the open-activity flag', () => {
  const code = session()
  const block = code.slice(code.indexOf('const sendTurnEnd'), code.indexOf('const tryBargeIn'))
  assert.match(block, /activityOpen = false/, 'turn end must clear the activity flag')
})

// ------------------------------------------------- pause is not a turn end

test('a long hold pause sends no turn end: nothing in the PTT path is time-based', () => {
  const code = session()
  const ptt = code.slice(
    code.indexOf("if (micMode.value === 'push_to_talk') {"),
    code.indexOf('// Open-mic mode')
  )

  // The only turn ends inside a hold are the explicit release edge and the
  // tap-mode timers. There must be no silence duration that ends a hold.
  assert.doesNotMatch(ptt, /sendTurnEnd\(/, 'a held PTT turn must never auto-end on silence')
  assert.doesNotMatch(ptt, /turn_complete/, 'a held PTT turn must never emit turn_complete on silence')

  // The tap timers are gated on the tap gesture, so hold mode never uses them.
  assert.match(
    code,
    /if \(talkTrigger\.value !== 'tap' \|\| !isTalking\.value\) return false/,
    'silence timers must be inert outside tap mode'
  )
})

test('release sends exactly one turn end', () => {
  const code = session()
  const watcher = code.slice(code.indexOf('watch(isTalking'), code.indexOf('// Reset open-mic turn state'))
  const ends = watcher.match(/sendTurnEnd\(/g) || []
  assert.equal(ends.length, 1, 'the isTalking watcher must call sendTurnEnd exactly once')
})

// ------------------------------------------------------ short press / tap

test('short press closes the activity and discards the empty reply', () => {
  const code = session()
  const watcher = code.slice(code.indexOf('watch(isTalking'), code.indexOf('// Reset open-mic turn state'))
  const cancel = watcher.slice(
    watcher.indexOf('if (pttVoicedCount < MIN_PTT_VOICED_CHUNKS)'),
    watcher.indexOf('console.log(`[LIVE] PTT released after')
  )

  assert.match(cancel, /cancelOpenTurn\('short-press'\)/, 'short press must close the activity')
  assert.match(cancel, /isWaitingAi\.value = false/, 'short press must not enter thinking')
  assert.doesNotMatch(cancel, /sendTurnEnd/, 'short press must not become a real turn')
  assert.doesNotMatch(cancel, /turn_complete/, 'short press must not send turn_complete')
})

test('tap cancel closes the activity instead of leaving it open', () => {
  const code = session()
  const block = code.slice(code.indexOf('const finalizeTapCancel'), code.indexOf('const cancelTapTurn'))
  assert.match(block, /cancelOpenTurn\('tap-cancel'\)/, 'tap cancel must close an open activity')
  assert.doesNotMatch(block, /turn_complete/, 'tap cancel must not send turn_complete')
})

test('tap auto-stop and tap-stop share the same release path as hold', () => {
  const code = session()
  // Auto-stop reasons only set the label; the watcher does the sending.
  assert.match(code, /pendingTurnEndReason = 'tap-silence'/, 'tap silence auto-stop label')
  assert.match(code, /pendingTurnEndReason = 'tap-max-duration'/, 'tap max-duration auto-stop label')
  assert.match(
    code,
    /const reason = pendingTurnEndReason \|\| 'ptt-release'/,
    'tap auto-stop must flow through the same release path'
  )
})

// ------------------------------------------------------------- barge-in

test('barge-in: Interrupt OFF defers turn_start so Kai is not cut off', () => {
  const code = session()
  const press = code.slice(code.indexOf('if (!oldVal && newVal) {'), code.indexOf('if (oldVal && !newVal) {'))

  assert.match(press, /tapOverKai = player\.isPlaying\.value/, 'press must record that Kai was speaking')
  assert.match(
    press,
    /if \(tapOverKai && !allowInterruption\.value\) \{[\s\S]*?deferring turn_start/,
    'Interrupt OFF over Kai must not open an activity'
  )
  assert.match(press, /sendTurnStart\('ptt-press'\)/, 'the normal press path still opens the turn')
})

test('barge-in: the deferred activity opens on the first forwarded chunk', () => {
  const code = session()
  const ptt = code.slice(
    code.indexOf("if (micMode.value === 'push_to_talk') {"),
    code.indexOf('// Open-mic mode')
  )
  const startIdx = ptt.indexOf("ensureTurnStarted('ptt-first-chunk')")
  const sendIdx = ptt.indexOf('ws.send(pcmBuffer)')

  assert.ok(startIdx > -1, 'PTT path must lazily open the activity')
  assert.ok(sendIdx > -1, 'PTT path must still send audio')
  assert.ok(startIdx < sendIdx, 'activityStart must precede the first forwarded chunk')
})

// ------------------------------------------------------------ safety net

test('every teardown path clears the open-activity flag', () => {
  const code = session()

  const cleanup = code.slice(code.indexOf('const cleanupMedia = () =>'), code.indexOf('const handleFatalError'))
  assert.match(cleanup, /activityOpen = false/, 'socket teardown must clear the flag')

  const start = code.slice(code.indexOf('const startCall'), code.indexOf('const endCall'))
  assert.match(start, /activityOpen = false/, 'a new session must start clean')

  const end = code.slice(code.indexOf('const endCall'))
  assert.match(end, /activityOpen = false/, 'ending a call must clear the flag')
})

test('mic loss and mute close an activity the socket still owns', () => {
  const code = session()

  const lost = code.slice(code.indexOf('const handleStreamEnded'), code.indexOf('let pendingTurnEndReason'))
  assert.match(lost, /cancelOpenTurn\('mic-lost'\)/, 'lost mic must close the open activity')

  const mute = code.slice(code.indexOf('watch(recorder.isMuted'))
  assert.match(mute, /cancelOpenTurn\('mute-mid-turn'\)/, 'mute must not strand an open activity')
})

test('mode switch closes a leftover PTT activity', () => {
  const code = session()
  const block = code.slice(code.indexOf('watch(micMode, (newVal)'), code.indexOf('// Switching Hold<->Tap'))
  assert.match(block, /cancelOpenTurn\('mode-switch'\)/, 'mode switch must not leave an activity open')
})

test('open mic opens and closes its own activity', () => {
  const code = session()
  const open = code.slice(code.indexOf('// Open-mic mode'), code.indexOf('}, handleStreamEnded)'))

  assert.match(open, /ensureTurnStarted\('open-mic-speech'\)/, 'open-mic speech must open the activity')
  assert.match(open, /ensureTurnStarted\('open-mic-barge-in'\)/, 'open-mic barge-in must open the activity')
  assert.match(open, /sendTurnEnd\('open-mic-silence'\)/, 'open-mic silence must close the activity')
})

test('activity start is emitted before audio in every forwarding path', () => {
  const code = session()

  // PTT: lazy open precedes the send.
  const ptt = code.slice(code.indexOf("if (micMode.value === 'push_to_talk') {"), code.indexOf('// Open-mic mode'))
  assert.ok(
    ptt.indexOf("ensureTurnStarted('ptt-first-chunk')") < ptt.indexOf('ws.send(pcmBuffer)'),
    'PTT activityStart must precede audio'
  )

  // Open mic: both forwarding branches open first.
  const open = code.slice(code.indexOf('// Open-mic mode'), code.indexOf('}, handleStreamEnded)'))
  const starts = [...open.matchAll(/ensureTurnStarted\('open-mic-[a-z-]+'\)/g)].map((m) => m.index)
  const sends = [...open.matchAll(/ws\.send\(pcmBuffer\)/g)].map((m) => m.index)
  assert.ok(starts.length >= 2, 'both open-mic branches must open the activity')
  assert.ok(starts[0] < sends[0], 'open-mic activityStart must precede the first chunk')
})
