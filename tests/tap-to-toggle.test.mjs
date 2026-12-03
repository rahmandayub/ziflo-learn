// Tap-to-toggle mic (Tahap 3): pure timing rules + wiring contracts.
import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'

import {
  TAP_TOGGLE_DEBOUNCE_MS,
  TAP_WARNING_MS,
  TAP_SILENCE_MS,
  TAP_NO_SPEECH_MS,
  TAP_BARGE_NO_SPEECH_MS,
  TAP_MAX_RECORD_MS,
  evaluateTapTick,
} from '../app/utils/tapTimers.ts'

const session = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')
const chatPage = () => readFileSync('app/components/chat/ChatPage.vue', 'utf8')
const inputBar = () => readFileSync('app/components/chat/InputBar.vue', 'utf8')
const settings = () => readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')
const recorder = () => readFileSync('app/composables/useAudioRecorder.ts', 'utf8')

// ---------------------------------------------------------------- constants

test('tap timing constants match the approved values', () => {
  assert.equal(TAP_TOGGLE_DEBOUNCE_MS, 250)
  assert.equal(TAP_WARNING_MS, 3000, 'warning at 3s of silence')
  assert.equal(TAP_SILENCE_MS, 4000, 'auto-stop at 4s of silence')
  assert.equal(TAP_NO_SPEECH_MS, 8000, 'never-spoke cancel at 8s')
  assert.equal(TAP_BARGE_NO_SPEECH_MS, 2000, 'over-Kai cancel at 2s')
  assert.equal(TAP_MAX_RECORD_MS, 60000, '60s hard cap')
})

// ------------------------------------------------- timer arming / warning

test('silence timers are NOT armed before the first voiced chunk', () => {
  const startedAt = 1000
  // 10s after tap start with zero voiced chunks: silence rules must not fire,
  // only the no-speech guard (at 8s).
  assert.equal(
    evaluateTapTick({ now: startedAt + 7000, startedAt, lastVoiceAt: 0, overKai: false }),
    null,
    'no auto-stop/warning before any voice'
  )
  assert.equal(
    evaluateTapTick({ now: startedAt + 8000, startedAt, lastVoiceAt: 0, overKai: false }),
    'cancel-no-speech',
    '8s with no voice cancels instead of sending'
  )
})

test('over-Kai tap with no speech cancels at 2s', () => {
  const startedAt = 1000
  assert.equal(
    evaluateTapTick({ now: startedAt + 1999, startedAt, lastVoiceAt: 0, overKai: true }),
    null
  )
  assert.equal(
    evaluateTapTick({ now: startedAt + 2000, startedAt, lastVoiceAt: 0, overKai: true }),
    'cancel-barge-silence'
  )
})

test('warning appears at 3s of silence, auto-stop at 4s', () => {
  const startedAt = 1000
  const lastVoiceAt = 2000
  assert.equal(
    evaluateTapTick({ now: lastVoiceAt + 2999, startedAt, lastVoiceAt, overKai: false }),
    null,
    'no warning before 3s'
  )
  assert.equal(
    evaluateTapTick({ now: lastVoiceAt + 3000, startedAt, lastVoiceAt, overKai: false }),
    'warn',
    'warning at exactly 3s'
  )
  assert.equal(
    evaluateTapTick({ now: lastVoiceAt + 3999, startedAt, lastVoiceAt, overKai: false }),
    'warn',
    'still warning just before 4s'
  )
  assert.equal(
    evaluateTapTick({ now: lastVoiceAt + 4000, startedAt, lastVoiceAt, overKai: false }),
    'end-silence',
    'auto-send at 4s'
  )
})

test('speaking again resets the silence clock (warning clears)', () => {
  const startedAt = 1000
  // Warning is showing at 3.5s of silence...
  assert.equal(
    evaluateTapTick({ now: 5500, startedAt, lastVoiceAt: 2000, overKai: false }),
    'warn'
  )
  // ...user speaks again at 5.6s: lastVoiceAt moves forward, warning clears.
  const resumedAt = 5600
  assert.equal(
    evaluateTapTick({ now: resumedAt + 2999, startedAt, lastVoiceAt: resumedAt, overKai: false }),
    null,
    'after resuming, no warning until 3s of NEW silence'
  )
  assert.equal(
    evaluateTapTick({ now: resumedAt + 3000, startedAt, lastVoiceAt: resumedAt, overKai: false }),
    'warn'
  )
  // And the turn does not auto-end on the OLD clock.
  assert.equal(
    evaluateTapTick({ now: 9600, startedAt, lastVoiceAt: resumedAt, overKai: false }),
    'end-silence',
    'auto-end only after 4s of the NEW silence'
  )
})

test('60s cap ends the turn even while speaking', () => {
  const startedAt = 1000
  assert.equal(
    evaluateTapTick({ now: startedAt + 59999, startedAt, lastVoiceAt: startedAt + 59000, overKai: false }),
    null
  )
  assert.equal(
    evaluateTapTick({ now: startedAt + 60000, startedAt, lastVoiceAt: startedAt + 59000, overKai: false }),
    'end-max',
    'hard cap wins over an active voice'
  )
})

// ------------------------------------------------------- store wiring

test('store: gesture setting, persistence, and default hold', () => {
  const code = session()
  assert.match(code, /export type TalkTrigger = 'hold' \| 'tap'/, 'must define TalkTrigger')
  assert.match(code, /TALK_TRIGGER_KEY = 'ziflo\.talkTrigger'/, 'must define the storage key')
  assert.match(code, /raw === 'tap' \? 'tap' : 'hold'/, 'unknown stored value falls back to hold')
  assert.match(code, /const talkTrigger = ref<TalkTrigger>\(readStoredTalkTrigger\(\)\)/, 'defaults to stored gesture')
  assert.match(code, /watch\(talkTrigger, \(value\) => writeStoredTalkTrigger\(value\)\)/, 'persists on change')
  assert.match(code, /typeof window === 'undefined'/, 'must guard localStorage access')
})

test('store: tap cancel never sends a turn to the backend', () => {
  const code = session()
  const cancelBlock = code.slice(code.indexOf('const cancelTapTurn'), code.indexOf('const handleStreamEnded'))
  assert.doesNotMatch(cancelBlock, /turn_complete/, 'cancel path must not send turn_complete')
  assert.doesNotMatch(cancelBlock, /sendTurnEnd/, 'cancel path must not call sendTurnEnd')
  assert.doesNotMatch(cancelBlock, /ws\.send/, 'cancel path must not write to the socket')
})

test('store: lost-mic path stops recording and returns to idle', () => {
  const code = session()
  assert.match(code, /const handleStreamEnded = \(\) =>/, 'must handle stream loss')
  const block = code.slice(code.indexOf('const handleStreamEnded'), code.indexOf('let pendingTurnEndReason'))
  assert.match(block, /isTalking\.value = false/, 'must clear recording state')
  assert.match(block, /recorder\.stopRecording\(\)/, 'must stop capture')
  assert.match(block, /resetTapState\(\)/, 'must clear tap timers')
  assert.doesNotMatch(block, /turn_complete/, 'must not fabricate a turn for audio never sent')
})

test('store: recorder is given the stream-ended fallback', () => {
  const code = session()
  assert.match(code, /startRecording\(\(pcmBuffer, rms\) => \{[\s\S]*\}, handleStreamEnded\)/, 'must pass the lost-mic callback')
})

test('store: switching gesture mid-capture ends the turn', () => {
  const code = session()
  const block = code.slice(code.indexOf('watch(talkTrigger, (next, prev)'))
  assert.match(block, /isTalking\.value = false/, 'must stop capture on gesture switch')
})

test('store: muting during a tap turn ends it', () => {
  const code = session()
  const block = code.slice(code.indexOf('watch(recorder.isMuted'))
  assert.match(block, /talkTrigger\.value === 'tap' && isTalking\.value/, 'mute must end tap turns')
})

test('store: barge-in stops Kai audio before forwarding mic chunks', () => {
  const code = session()
  const ptt = code.slice(code.indexOf("if (micMode.value === 'push_to_talk') {"), code.indexOf('// Open-mic mode'))
  const bargeIdx = ptt.indexOf('tryBargeIn(')
  const sendIdx = ptt.indexOf('ws.send(pcmBuffer)')
  assert.ok(bargeIdx > -1 && sendIdx > -1, 'both barge-in and send must exist')
  assert.ok(bargeIdx < sendIdx, 'tryBargeIn (which stops playback) must run before ws.send')
  assert.match(
    code,
    /player\.stopAll\(\)[\s\S]*ws\.send\(JSON\.stringify\(\{ type: 'interrupt'/,
    'playback must stop before the interrupt signal'
  )
})

test('store: tap over Kai with interruption off shows feedback, not silence', () => {
  const code = session()
  assert.match(
    code,
    /Tutor is speaking\. Turn on Interrupt in Settings to talk over them/,
    'must explain why the tap was refused'
  )
})

test('store: cancel and cap messages are user-facing', () => {
  const code = session()
  assert.match(code, /Didn't catch that\. Tap to try again/, 'cancel copy')
  assert.match(code, /Recording limit reached/, 'cap copy')
})

// ------------------------------------------------------- gesture layer

test('ChatPage: tap toggles, hold presses; double-tap is debounced', () => {
  const code = chatPage()
  assert.match(code, /TAP_TOGGLE_DEBOUNCE_MS = 250/, 'debounce constant present')
  assert.match(code, /isTalking\.value = !isTalking\.value/, 'tap toggles recording')
  assert.match(
    code,
    /if \(now - lastToggleAt < TAP_TOGGLE_DEBOUNCE_MS\) return/,
    'second toggle inside the window is ignored'
  )
  assert.match(code, /if \(talkTrigger\.value === 'tap'\) \{\s*const now = Date\.now\(\)/, 'tap branch in pressTalk')
})

test('ChatPage: releaseTalk is a no-op in tap mode', () => {
  const code = chatPage()
  assert.match(
    code,
    /const releaseTalk = \(\) => \{\s*if \(talkTrigger\.value === 'tap'\) return/,
    'pointerup/keyup must not stop a tap capture'
  )
})

test('ChatPage: key repeat is ignored and Space toggles in tap mode', () => {
  const code = chatPage()
  assert.match(code, /if \(e\.repeat\) return/, 'keydown must ignore auto-repeat')
  // keyup must not release in tap mode — releaseTalk itself returns early.
  assert.match(code, /const onKeyUp[\s\S]*?releaseTalk\(\)/, 'keyup routes through releaseTalk')
})

test('ChatPage: blur and visibility stop recording in both modes', () => {
  const code = chatPage()
  assert.match(code, /const onBlurStop = \(\) => \{\s*if \(!isTalking\.value\) return\s*isTalking\.value = false/, 'blur stops capture')
  assert.match(code, /addEventListener\('visibilitychange'/, 'visibilitychange registered')
  assert.match(code, /document\.visibilityState === 'hidden'/, 'hidden tab stops capture')
  assert.match(code, /removeEventListener\('visibilitychange'/, 'listener cleaned up')
  // The pointer backstop must not cancel a tap that just started.
  assert.match(
    code,
    /const onGlobalPointerRelease = \(\) => \{\s*if \(talkTrigger\.value === 'tap'\) return/,
    'pointerup must not cancel a tap in tap mode'
  )
})

// ------------------------------------------------------- captions / UI

test('InputBar: tap captions and unchanged hold captions', () => {
  const code = inputBar()
  assert.match(code, /return 'Tap to talk'/, 'tap idle caption')
  assert.match(code, /return props\.tapWarning \? 'Still there\? Tap to send' : 'Tap to send'/, 'tap recording caption + warning')
  assert.match(code, /'Processing…'/, 'tap processing caption')
  // Hold mode must be untouched.
  assert.match(code, /'Hold Space to talk'/, 'hold desktop caption unchanged')
  assert.match(code, /'Hold mic to talk'/, 'hold touch caption unchanged')
  assert.match(code, /'Release to send'/, 'hold recording caption unchanged')
})

test('InputBar: warning ring, aria-pressed, and notice region', () => {
  const code = inputBar()
  assert.match(code, /id="tapSilenceWarningRing"/, 'warning ring element')
  assert.match(code, /animate-tap-warning/, 'warning pulse class')
  assert.match(code, /\.animate-tap-warning,\s*\n\s*\.animate-pulse/, 'warning respects reduced motion')
  assert.match(code, /:aria-pressed="isRecordingState/, 'mic exposes pressed state')
  assert.match(code, /id="micNotice"/, 'transient notice element')
  assert.match(code, /aria-live="polite"/, 'notice is announced')
})

test('InputBar: recording icon is the stop square in both modes', () => {
  const code = inputBar()
  const recordingBlock = code.slice(code.indexOf('v-if="!isAiSpeaking && isRecordingState"'))
  assert.match(recordingBlock, /<rect x="6" y="6" width="12" height="12"/, 'stop icon while capturing')
})

test('InputBar: tap mode only disables the mic when interruption is off', () => {
  const code = inputBar()
  assert.match(code, /isTapBlockedByKai/, 'derives the blocked state')
  assert.match(
    code,
    /props\.talkTrigger === 'tap'\s*\?\s*props\.disabled \|\| isTapBlockedByKai\.value\s*:\s*props\.disabled \|\| isAiSpeaking\.value/,
    'hold mode keeps the speaking-disabled rule'
  )
})

test('SettingsPopover: talk-gesture row with both gestures and a tooltip', () => {
  const code = settings()
  assert.match(code, /defineModel<TalkTrigger>\('talkTrigger'/, 'gesture is a v-model')
  assert.match(code, /id="talkHoldBtn"/, 'hold option')
  assert.match(code, /id="talkTapBtn"/, 'tap option')
  assert.match(code, /aria-label="Talk gesture"/, 'grouped as a radio group distinct from the mic-mode picker')
  assert.doesNotMatch(code, /aria-label="Mic mode"/, 'gesture group must not reuse the mic-mode name')
  assert.match(code, /Hold to talk/, 'hold label')
  assert.match(code, /Tap to talk/, 'tap label')
  assert.match(code, /title="Tap once to start, tap again to send/, 'shortcut explained in a tooltip')
  // Only meaningful for push-to-talk.
  assert.match(code, /v-if="!props\.minimal && micMode === 'push_to_talk'"/, 'hidden for other input modes')
})

test('app.vue wires the gesture model into Settings', () => {
  const code = readFileSync('app/pages/app.vue', 'utf8')
  assert.match(code, /v-model:talkTrigger="talkTrigger"/, 'two-way binding')
})

test('FocusMode follows the gesture for copy and release', () => {
  const code = readFileSync('app/components/chat/FocusMode.vue', 'utf8')
  assert.match(code, /isTapMode/, 'derives tap mode')
  assert.match(code, /Tap the mic \(or press Space\) to start, tap again to send/, 'tap copy')
  assert.match(code, /if \(isTapMode\.value\) return\s*emit\('release-talk'\)|if \(isTapMode\.value\) return/, 'no release on tap')
})

// ------------------------------------------------------- state agreement

test('header and mic still agree in tap mode (single source of truth)', async () => {
  const { getScreenState, getStatusMeta } = await import('../app/composables/useScreenState.ts')
  // Tap capture is isTalking=true, exactly like hold capture.
  const recording = getScreenState('listening', 'listening', true)
  assert.equal(recording, 'recording', 'tap capture must be recording')
  const meta = getStatusMeta(recording, 'Kai', 'listening')
  assert.match(meta.dot, /rose-600/, 'header dot is red only while capturing')

  // Tap idle is not recording, so the header must not say Listening….
  const idle = getScreenState('listening', 'listening', false)
  assert.equal(idle, 'idle')
  assert.notEqual(getStatusMeta(idle, 'Kai', 'listening').label, 'Listening…')
})

test('recorder exposes track.onended as one lost-mic fallback', () => {
  const code = recorder()
  assert.match(code, /track\.onended = \(\) =>/, 'track end handler')
  assert.match(code, /onStreamEnded\?\.\(\)/, 'invokes the fallback callback')
  assert.match(code, /stopRecording\(\)[\s\S]*onStreamEnded/, 'stops capture before notifying')
})

test('hold mode regression: defaults and PTT path are untouched', () => {
  const code = session()
  assert.match(code, /talkTrigger = ref<TalkTrigger>\(readStoredTalkTrigger\(\)\)/, 'default comes from storage, which defaults to hold')
  // The PTT gates must still be keyed on micMode, not on the gesture.
  assert.match(code, /if \(micMode\.value !== 'push_to_talk'\) return/, 'mode gates unchanged')
  assert.match(code, /pttVoicedCount < MIN_PTT_VOICED_CHUNKS/, 'voice gate unchanged')
  assert.match(code, /MIN_PTT_VOICED_CHUNKS = 3/, 'threshold unchanged')
  const input = inputBar()
  assert.match(input, /return isTouchDevice\.value \? 'Hold mic to talk' : 'Hold Space to talk'/, 'hold caption untouched')
})

test('routes are split into landing, signin and app pages', () => {
  assert.ok(existsSync('app/pages/index.vue'), 'landing page must exist')
  assert.ok(existsSync('app/pages/signin.vue'), 'signin page must exist')
  assert.ok(existsSync('app/pages/app.vue'), 'app page must exist')
  const root = readFileSync('app/app.vue', 'utf8')
  assert.match(root, /<NuxtPage\s*\/?>/, 'root app.vue must render NuxtPage')
  assert.doesNotMatch(root, /useLiveSession/, 'root app.vue must hold no session state')
  assert.match(root, /\.chat-scroll-mask/, 'global styles must stay in the root so components keep them')
  const signin = readFileSync('app/pages/signin.vue', 'utf8')
  assert.doesNotMatch(signin, /\/auth['"\s]/, 'the signin route must never be spelled /auth')
})
