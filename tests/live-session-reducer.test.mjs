import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerNuxtResolver } from './helpers/nuxt-resolver.mjs'
import { installBrowserStubs } from './helpers/browser-stubs.mjs'

test('ChatMsg type supports isVoice and eliminates emoji placeholder', () => {
  const content = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  
  // Verify VOICE_PLACEHOLDER emoji string is removed or deprecated
  assert.equal(
    content.includes("export const VOICE_PLACEHOLDER = '🎤 Voice message…'"),
    false,
    'Emoji VOICE_PLACEHOLDER string should not be present'
  )

  // Verify ChatMsg type definition has isVoice boolean
  assert.match(
    content,
    /export type ChatMsg = \{[\s\S]*isVoice\?: boolean[\s\S]*\}/,
    'ChatMsg should have optional isVoice boolean'
  )

  // Verify ensureUserPlaceholder sets isVoice: true and text: ''
  assert.match(
    content,
    /isVoice:\s*true/,
    'ensureUserPlaceholder should set isVoice: true'
  )
})

test('TopNav and ChatStream use Kai illustrated avatar and no generic monogram/clip-art', () => {
  const headerContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')

  // Verify cartoon bearded man SVG paths are eliminated
  assert.equal(
    headerContent.includes('d="M12 12c2.21 0 4-1.79 4-4s-1.79-4-4-4-4 1.79-4 4 1.79 4 4 4zm0 2c-2.67 0-8 1.34-8 4v2h16v-2c0-2.66-5.33-4-8-4z"'),
    false,
    'Generic cartoon SVG avatar must not exist in TopNav'
  )

  // Verify authentic Kai avatar image is rendered in TopNav (bubbles are text-only by design)
  assert.match(
    headerContent,
    /src="\/kai-avatar\.png"/,
    'TopNav must render Kai illustrated avatar image'
  )
})

test('WelcomeView component renders authentic Kai avatar, headline, and start button', () => {
  const welcomeContent = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  // Renders authentic Kai avatar image
  assert.match(
    welcomeContent,
    /src="\/kai-avatar\.png"/,
    'WelcomeView must render authentic Kai avatar image'
  )

  // Has start button emitting start event
  assert.match(
    welcomeContent,
    /id="startSessionBtn"/,
    'WelcomeView must have #startSessionBtn'
  )

  assert.match(
    welcomeContent,
    /emit\('start'/,
    'WelcomeView must emit start when button clicked'
  )

  // Displays practice language and level indicator
  assert.match(
    welcomeContent,
    /id="languageLevelBtn"/,
    'WelcomeView must have #languageLevelBtn'
  )
})

test('ChatPage renders WelcomeView when idle with no messages, gating chat UI and footer', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')

  // Verifies WelcomeView is imported
  assert.match(
    chatPageContent,
    /import WelcomeView from '\.\/WelcomeView\.vue'/,
    'ChatPage must import WelcomeView'
  )

  // Verifies isInitialWelcome computed definition
  assert.match(
    chatPageContent,
    /const isInitialWelcome = computed\(\(\) => status\.value === 'idle' && messages\.value\.length === 0\)/,
    'ChatPage must compute isInitialWelcome when status is idle and messages array is empty'
  )

  // Verifies WelcomeView conditional rendering
  assert.match(
    chatPageContent,
    /<WelcomeView[\s\S]*v-if="isInitialWelcome"/,
    'ChatPage must render WelcomeView when isInitialWelcome is true'
  )

  // Verifies chat stream & header gated on !isInitialWelcome
  assert.match(
    chatPageContent,
    /v-if="!isInitialWelcome"/,
    'ChatPage must gate TutorHeader, ChatStream, and footer on !isInitialWelcome'
  )
})

test('useLiveSession initializes messages to empty array for initial WelcomeView', () => {
  const composableContent = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // Verify initial messages is empty array
  assert.match(
    composableContent,
    /const messages = ref<ChatMsg\[\]>\(\[\]\)/,
    'useLiveSession must initialize messages to empty array'
  )

  // Verify clearMessages resets to empty array
  assert.match(
    composableContent,
    /const clearMessages = \(\) => \{\s*messages\.value = \[\]/,
    'clearMessages must reset messages to empty array'
  )

  // Verify endCall resets messages to empty array
  assert.match(
    composableContent,
    /const endCall = \(\) => \{[\s\S]*messages\.value = \[\]/,
    'endCall must reset messages to empty array so session returns to WelcomeView'
  )

  // Verify greetingFor eliminates waving emoji
  assert.equal(
    composableContent.includes('👋'),
    false,
    'greetingFor must not contain waving emoji'
  )
})

test('Mic icon is consolidated to InputBar voice-first controls', () => {
  const headerContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // TopNav no longer has redundant muteBtn
  assert.equal(
    headerContent.includes('id="muteBtn"'),
    false,
    'TopNav must not contain redundant #muteBtn'
  )

  // InputBar has 88px coral micBtn
  assert.match(
    inputBarContent,
    /id="micBtn"/,
    'InputBar must have central #micBtn'
  )
})

test('ChatStream eliminates placeholder greeting text before streaming, relying on skeleton load', () => {
  const streamContent = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // ChatStream must NOT render greetingFor placeholder text
  assert.equal(
    streamContent.includes('greetingFor'),
    false,
    'ChatStream must not use greetingFor placeholder text'
  )

  // ChatStream retains skeleton loader when messages array is empty
  assert.match(
    streamContent,
    /v-if="messages\.length === 0"/,
    'ChatStream must show skeleton when messages.length === 0'
  )

  // The Kai-speaking skeleton must not render while the last message is an
  // untranscribed voice placeholder: ending that user turn is exactly what
  // triggers the reply, so the dead-grey box next to a pulsing pill is a lie
  assert.match(
    streamContent,
    /v-if="status === 'speaking' && messages\[messages\.length - 1\]\?\.role === 'user' && messages\[messages\.length - 1\]\?\.text"/,
    'Speaking skeleton must require transcribed text on the last user bubble'
  )

  // The stream never renders in-flight captures at all
  assert.match(
    streamContent,
    /<template v-if="!msg\.hidden">/,
    'ChatStream must skip hidden in-flight captures'
  )
})

test('useLiveSession ensures voice bubble on real voice and removes untranscribed voice bubble on Kai response', () => {
  const composableContent = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // ensureUserPlaceholder creates a hidden in-flight capture that can never
  // paint: the template skips hidden messages, the first transcript unhides
  assert.match(
    composableContent,
    /const ensureUserPlaceholder = \(\) => \{[\s\S]*?const msg: ChatMsg = \{[\s\S]*?role: 'user',[\s\S]*?isVoice: true,\s*hidden: true,/,
    'ensureUserPlaceholder must create a hidden voice capture'
  )
  assert.match(
    composableContent,
    /\/\/ First transcript word: this capture is real, so it may paint\.\s*delete last\.hidden/,
    'first transcript word must unhide the capture'
  )

  // Kai response removes preceding untranscribed voice bubbles
  assert.match(
    composableContent,
    /if \(role === 'tutor'\) \{[\s\S]*dropEmptyVoicePlaceholders\(\)/,
    'appendChatMessage must remove untranscribed voice bubbles when Kai streams response'
  )

  // The pop loop lives in one helper reused by every turn-end path
  assert.match(
    composableContent,
    /const dropEmptyVoicePlaceholders = \(\) => \{[\s\S]*lastMsg\.role === 'user' && lastMsg\.isVoice && !lastMsg\.text[\s\S]*messages\.value\.pop\(\)/,
    'dropEmptyVoicePlaceholders must pop empty user voice bubbles'
  )

  // An empty placeholder self-heals when the server never answers a
  // noise-only turn: armed on creation with a TTL, dropped by identity check
  assert.match(
    composableContent,
    /const msg: ChatMsg = \{[\s\S]*?isVoice: true,[\s\S]*?hidden: true,[\s\S]*?pushCapped\(msg\)[\s\S]*?armEmptyVoiceSweeper\(msg\.id\)/,
    'ensureUserPlaceholder must arm the TTL sweeper on the new placeholder'
  )
  assert.match(
    composableContent,
    /setTimeout\(\(\) => \{[\s\S]*?last\.id === placeholderId && last\.role === 'user' && last\.isVoice && !last\.text[\s\S]*?messages\.value\.pop\(\)[\s\S]*?\}, EMPTY_VOICE_TTL_MS\)/,
    'sweeper must pop only the still-empty placeholder it was armed for'
  )
})

test('PTT turn is voice-gated: pressing without speaking leaves no bubble and sends no turn end', () => {
  const composableContent = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // Press must not create the bubble eagerly: it only resets counters and
  // notifies the backend. The raw ws.send moved into sendTurnStart() when the
  // turn boundary became manual-VAD activityStart (auto-VAD is now disabled),
  // so the press site asserts the helper call and the helper asserts the frame.
  assert.match(
    composableContent,
    /pttChunkCount = 0\n\s*pttVoicedCount = 0\n\s*droppedChunkCount = 0[\s\S]*?sendTurnStart\('ptt-press'\)/,
    'PTT press must reset counters and open the turn without opening a bubble'
  )
  assert.match(
    composableContent,
    /const sendTurnStart = \(reason: string\) => \{[\s\S]*?ws\.send\(JSON\.stringify\(\{ type: 'turn_start', turn_id: turnSeq \}\)\)[\s\S]*?activityOpen = true/,
    'sendTurnStart must send exactly one turn_start and mark the activity open'
  )

  // The bubble opens on sustained voice above the noise gate, not on an
  // isolated noise spike
  assert.match(
    composableContent,
    /if \(rms >= noiseThreshold\.value\) \{\s*if \(pttVoicedCount === MIN_PTT_VOICED_CHUNKS - 1\) ensureUserPlaceholder\(\)/,
    'PTT must open the voice bubble only after sustained voiced chunks'
  )

  // Release cancels when no sustained voice was captured
  assert.match(
    composableContent,
    /if \(pttVoicedCount < MIN_PTT_VOICED_CHUNKS\) \{[\s\S]*dropEmptyVoicePlaceholders\(\)[\s\S]*return\s*\}\s*debug\('ptt\.released'/,
    'Release without sustained voice must drop the placeholder and skip sendTurnEnd'
  )

  // sendTurnEnd always ends a real voice turn: a placeholder that never
  // fills is swept by the TTL sweeper instead of a kill switch here, so a
  // real turn is never dropped while waiting for its late transcript
  assert.match(
    composableContent,
    /const sendTurnEnd = \(reason: string\) => \{\s*if \(!ws \|\| ws\.readyState !== WebSocket\.OPEN\) return\s*finalizeUserVoiceTurn\(\)/,
    'sendTurnEnd must finalize real voice turns unconditionally'
  )

  // No turn-end path may conjure an empty voice bubble
  assert.equal(
    composableContent.includes("text: '', streaming: false, isVoice: true"),
    false,
    'finalizeUserVoiceTurn must not push a contentless voice bubble'
  )
})

test('TopNav fuses tutor session identity and in-call hang up button', () => {
  const topNavContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const appContent = readFileSync('app/pages/app.vue', 'utf8')

  // TopNav defines in-call props
  assert.match(
    topNavContent,
    /persona\?: string/,
    'TopNav must accept persona prop'
  )

  // TopNav defines end-call emit
  assert.match(
    topNavContent,
    /\(e: 'end-call'\): void/,
    'TopNav must define end-call emit'
  )

  // TopNav renders #hangUpBtn for ending call
  assert.match(
    topNavContent,
    /id="hangUpBtn"/,
    'TopNav must include #hangUpBtn for ending call'
  )

  assert.match(
    topNavContent,
    /@click="(onEndClick|emit\('end-call'\))"/,
    'TopNav #hangUpBtn must trigger end-call action'
  )

  assert.match(
    topNavContent,
    /emit\('end-call'\)/,
    'TopNav must emit end-call'
  )

  // app.vue passes props and listens to end-call on TopNav
  assert.match(
    appContent,
    /<TopNav[\s\S]*:persona="persona"[\s\S]*@end-call="hangUp"/,
    'app.vue must pass persona and bind @end-call="hangUp" on TopNav'
  )
})

test('ChatPage eliminates secondary TutorHeader for header-less chat flow', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')

  // ChatPage must not import TutorHeader
  assert.equal(
    chatPageContent.includes("import TutorHeader from './TutorHeader.vue'"),
    false,
    'ChatPage must not import TutorHeader'
  )

  // ChatPage must not render TutorHeader component tag
  assert.equal(
    chatPageContent.includes('<TutorHeader'),
    false,
    'ChatPage must not render <TutorHeader'
  )

  // ChatPage renders ChatStream directly under active view
  assert.match(
    chatPageContent,
    /<template v-if="!isInitialWelcome">[\s\S]*<ChatStream/,
    'ChatPage must render ChatStream directly when !isInitialWelcome'
  )
})

test('WelcomeView streamlines into ambient hero matching design reference', () => {
  const welcomeContent = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  // WelcomeView eliminates heavy w-20 / w-24 avatar box
  assert.equal(
    welcomeContent.includes('w-20 h-20 sm:w-24 sm:h-24'),
    false,
    'WelcomeView must not have oversized avatar box w-20 / w-24'
  )

  // WelcomeView retains essential IDs and emit
  assert.match(
    welcomeContent,
    /id="startSessionBtn"/,
    'WelcomeView must have #startSessionBtn'
  )
  assert.match(
    welcomeContent,
    /id="languageLevelBtn"/,
    'WelcomeView must have #languageLevelBtn'
  )
})

test('TopNav and WelcomeView implement Ziflo branding and desktop balance', () => {
  const topNavContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const welcomeContent = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')
  const appContent = readFileSync('app/pages/app.vue', 'utf8')

  // app.vue gates TopNav with !isInitialWelcome so Welcome view is clean
  assert.match(
    appContent,
    /<TopNav[\s\S]*v-if="!isInitialWelcome"/,
    'app.vue must gate TopNav on !isInitialWelcome for header-less welcome'
  )

  // WelcomeView includes Ziflo brand
  assert.match(
    welcomeContent,
    /Ziflo/,
    'WelcomeView must include Ziflo brand'
  )

  // TopNav includes Ziflo brand
  assert.match(
    topNavContent,
    /Ziflo/,
    'TopNav must include Ziflo brand'
  )
})

test('useLiveSession appends user transcript chunks to active user turn without fragmentation', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // When speaker is 'user' and last message is 'user', it appends to last.text even if last.streaming is false
  assert.match(
    code,
    /if\s*\(\s*last\s*&&\s*last\.role\s*===\s*role\s*&&\s*\(last\.streaming\s*\|\|\s*role\s*===\s*['"]user['"]\)\s*\)/,
    'appendChatMessage must append user speech chunks to active user message without splitting into fragmented bubbles'
  )

  // A turn-scoped transcript is routed by turnId, so late words from an older
  // turn cannot be appended to a newer bubble (or split one sentence in two).
  assert.match(
    code,
    /if \(role === 'user' && turnId !== undefined\) \{[\s\S]*?const owner = findTurnMessage\(turnId\)/,
    'appendChatMessage must route user transcript by turn id before positional append'
  )

  // A correction never rewrites the learner's words: it is applied to the
  // turn's own bubble through the turn-bound decision step.
  assert.match(
    code,
    /const decision = decideCorrection\(/,
    'learning_feedback must go through the turn-bound correction decision'
  )
  assert.doesNotMatch(
    code,
    /target\.text\s*=\s*analysis\.original/,
    'reducer must not overwrite the transcript with the model sentence'
  )
})

test('barge-in turn overlap resets lastTurnCompleteId so subsequent turn_complete is not dropped', async () => {
  registerNuxtResolver()
  const restoreBrowser = installBrowserStubs()

  const BaseWorkletNode = globalThis.AudioWorkletNode
  let latestWorklet = null
  globalThis.AudioWorkletNode = class extends BaseWorkletNode {
    constructor(...args) {
      super(...args)
      latestWorklet = this
    }
  }

  const sockets = []
  const savedWebSocket = globalThis.WebSocket
  globalThis.WebSocket = class FakeWebSocket {
    static OPEN = 1
    constructor(url) {
      this.url = url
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

  const savedFetch = globalThis.fetch
  globalThis.fetch = async () => ({
    ok: true,
    status: 200,
    json: async () => ({ callActive: false, callsLeft: 50, minutesLeft: 240 }),
  })

  const { useLiveSession } = await import('../app/composables/useLiveSession.ts')
  const store = useLiveSession()
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
  const socket = () => sockets[sockets.length - 1]
  const emit = (msg) => socket().onmessage({ data: JSON.stringify(msg) })
  const lastTurnStartId = () => {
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
  const sendVoicedChunks = () => {
    for (let i = 0; i < 3; i++) {
      latestWorklet.port.onmessage({ data: { buffer: new ArrayBuffer(2560), rms: 0.1 } })
    }
  }

  try {
    store.endCall()
    await sleep(5)
    await store.startCall()
    await sleep(10)
    socket().onopen?.()
    emit({ type: 'status', status: 'listening', session_id: 'barge-in-test' })

    // Turn 1: user speaks and Kai starts replying.
    store.isTalking.value = true
    await sleep(5)
    sendVoicedChunks()
    store.isTalking.value = false
    await sleep(5)
    const turn1 = lastTurnStartId()
    emit({ type: 'transcript', speaker: 'user', message: 'Hello Kai', turn_id: turn1 })
    emit({ type: 'audio', data: 'AA==' })
    emit({ type: 'transcript', speaker: 'kai', message: 'Let me explain that...', turn_id: turn1 })

    // Barge-in (Turn 2): sendTurnStart mints turn2 while Kai is still speaking.
    // Backend advances turnSeq = turn2, then Gemini's interrupted turnComplete
    // for turn 1 arrives tagged with turn_id = turn2 BEFORE sendTurnEnd runs.
    store.isTalking.value = true
    await sleep(5)
    const turn2 = lastTurnStartId()
    assert.equal(turn2, turn1 + 1, 'barge-in mints a new turn id')
    emit({ type: 'interrupted' })
    emit({ type: 'turn_complete', turn_id: turn2 })

    // User finishes speaking Turn 2 -> sendTurnEnd sends turn_complete for turn2.
    sendVoicedChunks()
    store.isTalking.value = false
    await sleep(5)

    // Kai replies to Turn 2, then Turn 2's real turn_complete arrives with turn_id = turn2.
    emit({ type: 'transcript', speaker: 'user', message: 'Actually wait', turn_id: turn2 })
    emit({ type: 'transcript', speaker: 'kai', message: 'Sure, go ahead!', turn_id: turn2 })
    const kaiTurn2 = store.messages.value.find((m) => m.role === 'tutor' && m.turnId === turn2)
    assert.ok(kaiTurn2, 'Kai bubble for turn 2 must exist')
    assert.equal(kaiTurn2.streaming, true, 'Kai bubble starts streaming')

    emit({ type: 'turn_complete', turn_id: turn2 })
    await sleep(10)

    assert.equal(
      kaiTurn2.streaming,
      false,
      'post-barge-in turn_complete for turn2 must NOT be dropped as a duplicate'
    )

    // Also verify case 'interrupted' itself clears lastTurnCompleteId when an
    // interrupted turn_complete lands before the interrupted event.
    store.isTalking.value = true
    await sleep(5)
    const turn3 = lastTurnStartId()
    emit({ type: 'turn_complete', turn_id: turn3 })
    emit({ type: 'interrupted' })
    emit({ type: 'transcript', speaker: 'kai', message: 'Resuming after interrupt', turn_id: turn3 })
    emit({ type: 'turn_complete', turn_id: turn3 })
    await sleep(10)
    const kaiTurn3 = store.messages.value.find((m) => m.role === 'tutor' && m.turnId === turn3)
    assert.ok(kaiTurn3, 'Kai bubble for turn 3 must exist')
    assert.equal(kaiTurn3.streaming, false, 'turn_complete after interrupted must not be dropped')
  } finally {
    store.endCall()
    globalThis.fetch = savedFetch
    globalThis.WebSocket = savedWebSocket
    restoreBrowser()
  }
})

