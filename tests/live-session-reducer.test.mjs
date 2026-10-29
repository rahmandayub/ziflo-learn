import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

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
    /export type ChatMsg = \{[^}]*isVoice\?: boolean[^}]*\}/,
    'ChatMsg should have optional isVoice boolean'
  )

  // Verify ensureUserPlaceholder sets isVoice: true and text: ''
  assert.match(
    content,
    /isVoice:\s*true/,
    'ensureUserPlaceholder should set isVoice: true'
  )
})

test('TopNav and ChatStream use monogram avatars and no cartoon clip-art', () => {
  const headerContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const streamContent = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Verify cartoon bearded man SVG paths are eliminated
  assert.equal(
    headerContent.includes('d="M12 12c2.21 0 4-1.79 4-4s-1.79-4-4-4-4 1.79-4 4 1.79 4 4 4zm0 2c-2.67 0-8 1.34-8 4v2h16v-2c0-2.66-5.33-4-8-4z"'),
    false,
    'Generic cartoon SVG avatar must not exist in TopNav'
  )

  // Verify monogram initial calculation is present
  assert.match(
    headerContent,
    /avatarInitial = computed\(\(\) => \(props\.persona \|\| 'Kai'\)\.charAt\(0\)\.toUpperCase\(\)\)/,
    'TopNav must compute uppercase avatarInitial from persona'
  )

  // Verify monogram squircle avatar element is present in header
  assert.match(
    headerContent,
    /\{\{\s*avatarInitial\s*\}\}/,
    'TopNav must display the avatarInitial'
  )

  // Verify monogram squircle avatar element is present in stream
  assert.match(
    streamContent,
    /\{\{\s*\(persona \|\| 'Kai'\)\.charAt\(0\)\.toUpperCase\(\)\s*\}\}/,
    'ChatStream must display the persona monogram initial'
  )
})

test('WelcomeView component renders monogram avatar, persona greeting, and start button', () => {
  const welcomeContent = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  // Computes monogram initial
  assert.match(
    welcomeContent,
    /avatarInitial = computed\(\(\) => \(props\.persona \|\| 'Kai'\)\.charAt\(0\)\.toUpperCase\(\)\)/,
    'WelcomeView must compute uppercase avatarInitial from persona'
  )

  // Has start button emitting start event
  assert.match(
    welcomeContent,
    /id="startSessionBtn"/,
    'WelcomeView must have #startSessionBtn'
  )

  assert.match(
    welcomeContent,
    /emit\('start'\)/,
    'WelcomeView must emit start when button clicked'
  )

  // Displays interactive language and level selectors
  assert.match(
    welcomeContent,
    /id="welcomeLanguageSelect"/,
    'WelcomeView must have #welcomeLanguageSelect'
  )

  assert.match(
    welcomeContent,
    /id="welcomeLevelSelect"/,
    'WelcomeView must have #welcomeLevelSelect'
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

test('Mic icon is consolidated to InputBar as mute toggle and removed from top header', () => {
  const headerContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // TopNav no longer has redundant muteBtn
  assert.equal(
    headerContent.includes('id="muteBtn"'),
    false,
    'TopNav must not contain redundant #muteBtn'
  )

  // InputBar micBtn acts as mute/unmute toggle
  assert.match(
    inputBarContent,
    /@click="emit\('toggle-mute'\)"/,
    'InputBar #micBtn must toggle mute on click'
  )

  assert.match(
    inputBarContent,
    /\(e: 'toggle-mute'\): void/,
    'InputBar must define toggle-mute emit'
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
})

test('useLiveSession ensures voice bubble on mic open and removes untranscribed voice bubble on Kai response', () => {
  const composableContent = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // ensureUserPlaceholder creates streaming user voice bubble
  assert.match(
    composableContent,
    /const ensureUserPlaceholder = \(\) => \{[\s\S]*pushCapped\(\{\s*id:\s*nextMsgId\+\+,\s*role:\s*'user',\s*text:\s*'',\s*streaming:\s*true,\s*isVoice:\s*true\s*\}\)/,
    'ensureUserPlaceholder must push streaming voice bubble'
  )

  // PTT press triggers ensureUserPlaceholder
  assert.match(
    composableContent,
    /console\.log\('\[LIVE\] PTT pressed\. Sending turn_start\.\.\.'\)[\s\S]*ensureUserPlaceholder\(\)/,
    'PTT press must call ensureUserPlaceholder'
  )

  // Kai response removes preceding untranscribed voice bubbles
  assert.match(
    composableContent,
    /if \(role === 'kai'\) \{[\s\S]*lastMsg\.role === 'user' && lastMsg\.isVoice && !lastMsg\.text[\s\S]*messages\.value\.pop\(\)/,
    'appendChatMessage must remove untranscribed voice bubbles when Kai streams response'
  )
})

test('TopNav fuses tutor session identity and in-call hang up button', () => {
  const topNavContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const appContent = readFileSync('app/app.vue', 'utf8')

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

  // TopNav renders #hangUpBtn when in-call
  assert.match(
    topNavContent,
    /id="hangUpBtn"/,
    'TopNav must include #hangUpBtn for ending call'
  )

  assert.match(
    topNavContent,
    /@click="emit\('end-call'\)"/,
    'TopNav #hangUpBtn must emit end-call'
  )

  // TopNav renders tutor monogram avatar initial in active session
  assert.match(
    topNavContent,
    /avatarInitial/,
    'TopNav must compute avatarInitial'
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

test('WelcomeView streamlines into ambient header-less hero without oversized avatar box', () => {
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
    /id="welcomeLanguageSelect"/,
    'WelcomeView must have #welcomeLanguageSelect'
  )
  assert.match(
    welcomeContent,
    /id="welcomeLevelSelect"/,
    'WelcomeView must have #welcomeLevelSelect'
  )
})

test('TopNav and WelcomeView implement Solution 2 for desktop balance and header-less welcome', () => {
  const topNavContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const welcomeContent = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')
  const appContent = readFileSync('app/app.vue', 'utf8')

  // TopNav constrains content to centered column (max-w-4xl) rather than stretching to corners
  assert.match(
    topNavContent,
    /max-w-4xl\s+mx-auto/,
    'TopNav must constrain header content to max-w-4xl mx-auto for desktop balance'
  )

  // app.vue gates TopNav with !isInitialWelcome so Welcome view is truly header-less
  assert.match(
    appContent,
    /<TopNav[\s\S]*v-if="!isInitialWelcome"/,
    'app.vue must gate TopNav on !isInitialWelcome for header-less welcome'
  )

  // WelcomeView includes Ziflo brand in center hero
  assert.match(
    welcomeContent,
    /Ziflo/,
    'WelcomeView must include Ziflo brand in centered hero'
  )
})





