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

test('TutorHeader and ChatStream use monogram avatars and no cartoon clip-art', () => {
  const headerContent = readFileSync('app/components/chat/TutorHeader.vue', 'utf8')
  const streamContent = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Verify cartoon bearded man SVG paths are eliminated
  assert.equal(
    headerContent.includes('d="M12 12c2.21 0 4-1.79 4-4s-1.79-4-4-4-4 1.79-4 4 1.79 4 4 4zm0 2c-2.67 0-8 1.34-8 4v2h16v-2c0-2.66-5.33-4-8-4z"'),
    false,
    'Generic cartoon SVG avatar must not exist in TutorHeader'
  )

  // Verify monogram initial calculation is present
  assert.match(
    headerContent,
    /avatarInitial = computed\(\(\) => \(props\.persona \|\| 'Kai'\)\.charAt\(0\)\.toUpperCase\(\)\)/,
    'TutorHeader must compute uppercase avatarInitial from persona'
  )

  // Verify monogram squircle avatar element is present in header
  assert.match(
    headerContent,
    /\{\{\s*avatarInitial\s*\}\}/,
    'TutorHeader must display the avatarInitial'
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

test('Mic icon is consolidated to InputBar as mute toggle and removed from TutorHeader', () => {
  const headerContent = readFileSync('app/components/chat/TutorHeader.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // Header no longer has redundant muteBtn
  assert.equal(
    headerContent.includes('id="muteBtn"'),
    false,
    'TutorHeader must not contain redundant #muteBtn'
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
