import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Spacebar PTT allows #micBtn focus and keyboard operation', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // isInteractiveFocused excludes micBtn so Space keydown is not discarded when micBtn is active
  assert.match(
    chatPageContent,
    /el\.id\s*===\s*['"]micBtn['"]/,
    'isInteractiveFocused must exclude #micBtn'
  )

  // InputBar micBtn has keyboard event handler for Space/Enter
  assert.match(
    inputBarContent,
    /@keydown\.space\.prevent|@keydown\.enter\.prevent/,
    '#micBtn must handle keyboard Space/Enter events'
  )
})

test('User mic waveform does not leak AI speaking volume', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')

  // displayedVolume for mic waveform must not return aiVolume when speaking
  assert.equal(
    chatPageContent.includes("if (status.value === 'speaking') return aiVolume.value"),
    false,
    'displayedVolume must not return aiVolume when speaking'
  )
})

test('TopNav provides reset or return to Welcome path upon call end', () => {
  const topNavContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const appContent = readFileSync('app/app.vue', 'utf8')

  // TopNav has request-reset emit or reset action
  assert.match(
    topNavContent,
    /request-reset/,
    'TopNav must emit or handle request-reset'
  )

  // app.vue handles request-reset from TopNav
  assert.match(
    appContent,
    /@request-reset="showReset = true"/,
    'app.vue must handle @request-reset on TopNav'
  )
})

test('Inline correction uses whole word matching and accessible annotation', () => {
  const streamContent = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Accessible hiding of floating annotation text
  assert.match(
    streamContent,
    /aria-hidden="true"/,
    'Floating annotation must have aria-hidden="true"'
  )

  // Word boundary regex or helper for replacement
  assert.match(
    streamContent,
    /RegExp|\\b/,
    'ChatStream must match whole word boundaries for correction'
  )
})

test('InputBar synchronizes keyboard mode with micMode prop', () => {
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // isKeyboardMode computed or synced with micMode === 'text'
  assert.match(
    inputBarContent,
    /isKeyboardMode = computed\(\(\) => props\.micMode === 'text'\)|watch\(\(\) => props\.micMode/,
    'InputBar must synchronize isKeyboardMode with micMode prop'
  )
})

test('WelcomeView starter chips use responsive grid for small screens', () => {
  const welcomeContent = readFileSync('app/components/chat/WelcomeView.vue', 'utf8')

  // Grid must allow 2 columns on small screens: grid-cols-2 sm:grid-cols-3
  assert.match(
    welcomeContent,
    /grid-cols-2\s+sm:grid-cols-3/,
    'WelcomeView starters must use grid-cols-2 sm:grid-cols-3'
  )
})

