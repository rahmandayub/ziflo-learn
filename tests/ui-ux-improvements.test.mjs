import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Correction bubble is a light indicator: marked sentence plus a chevron toggle', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // The bubble marks the wrong words in the learner's sentence and shows a
  // tiny chevron toggle. The corrected sentence may appear inline, but only
  // inside the collapsed-by-default peek (fixed sentence as link); the rule
  // and examples still live in Live Notes only.
  assert.match(content, /correction-mark/, 'Wrong words must be marked inline')
  assert.match(content, /correction-toggle/, 'Bubble shows a chevron toggle, not a pill chip')
  assert.match(content, /seek-correction/, 'Toggle must focus the matching Live Notes card')
  assert.match(content, /isPeekOpen|expandedPeekId/, 'Corrected sentence lives behind a peek toggle')
  assert.doesNotMatch(content, /notes\.better/, 'Peek has no BETTER label')
  assert.doesNotMatch(
    content,
    /getRule\(/,
    'Bubble must not render the rule'
  )
})

test('Every user bubble displays appropriate feedback state indicator', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Checking / pending state
  assert.match(content, /chat\.checking/, 'User bubble must support checking/pending state')
  assert.match(content, /aria-label="Checking grammar"/, 'Pending state must provide accessible aria-label')

  // Looks good / correct state
  assert.match(content, /chat\.looksGood/, 'User bubble must support "Looks good" state')
  assert.match(content, /:aria-label="t\('chat\.looksGood'\)"/, 'Looks good must have accessible label')
})

test('Grammar actions live in Live Notes panel, bubble stays compact (Tahap1)', () => {
  const bubble = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

  // Bubble: compact only, no duplicated actions
  assert.doesNotMatch(bubble, /Got it/, 'Bubble must not contain Got-it (single transient card)')
  assert.match(bubble, /seek-correction/, 'Bubble correction must seek panel card')

  // Panel: single Save + Why? with examples
  assert.match(panel, /Why\?/, 'Panel must have Why? toggle')
  assert.match(panel, /Save/, 'Panel must have single Save bookmark')
  assert.match(panel, /✓/, 'Panel Why? expansion must show correct example')
  assert.match(panel, /✗/, 'Panel Why? expansion must show incorrect example')
})

test('useSavedCorrections provides reactive localStorage persistence and dedupe', () => {
  const content = readFileSync('app/composables/useSavedCorrections.ts', 'utf8')

  assert.match(content, /ziflo:saved-corrections:v1/, 'Must use versioned localStorage key')
  assert.match(content, /isSaved/, 'Must expose isSaved check')
  assert.match(content, /toggle/, 'Must expose toggle helper')
  assert.match(content, /clear/, 'Must expose clear helper')
  assert.match(content, /MAX_SAVED_CORRECTIONS|200/, 'Must cap saved corrections')
  assert.match(content, /addEventListener\(['"]storage['"]/, 'Must support cross-tab sync via storage event')
})

test('TopNav and InputBar implement conversation states with synchronized visual treatments', () => {
  const navContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const inputContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')
  const liveSession = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  const screenState = readFileSync('app/composables/useScreenState.ts', 'utf8')

  // Conversation state machine types
  assert.match(liveSession, /export type ConversationState =/, 'Must export ConversationState type')
  assert.match(liveSession, /'ai_speaking'/, 'Must define ai_speaking state')
  assert.match(liveSession, /'thinking'/, 'Must define thinking state')

  // Single source of truth
  assert.match(screenState, /recording/, 'ScreenState must define recording')
  assert.match(navContent, /useScreenState|screenState/, 'TopNav must consume screenState')
  assert.match(inputContent, /screenState|isAiSpeaking/, 'InputBar must sync via screenState')
  assert.match(screenState, /is speaking…/, 'ScreenState must provide speaking label')
  assert.match(screenState, /Thinking…/, 'ScreenState must provide Thinking label')
  assert.match(screenState, /bg-sky-500/, 'ScreenState must map speaking to sky dot')
  assert.match(screenState, /bg-amber-500/, 'ScreenState must map processing to amber')

  // InputBar mic states
  assert.match(inputContent, /Kai is speaking…/, 'InputBar displays "Kai is speaking…"')
  assert.match(inputContent, /Thinking…/, 'InputBar displays "Thinking…"')
})

test('End button uses outlined destructive style with confirmation dialog', () => {
  const navContent = readFileSync('app/components/chat/TopNav.vue', 'utf8')

  // Destructive outline styling
  assert.match(navContent, /border-rose-300|text-rose-700/, 'End button must use outlined destructive rose styling')
  
  // Confirmation dialog
  assert.match(navContent, /showConfirmEnd/, 'TopNav must track confirmation dialog visibility')
  assert.match(navContent, /End session\?/, 'Must have "End session?" confirmation dialog title')
  assert.match(navContent, /role="alertdialog"/, 'Confirmation dialog must have alertdialog role')
})

test('Backend Gemini Live prompt keeps code-switching handling language-neutral', () => {
  const clientContent = readFileSync('backend/internal/gemini/client.go', 'utf8')

  assert.match(clientContent, /Code-switching/, 'Prompt must contain code-switching instructions')
  assert.match(clientContent, /In English you could say/, 'Prompt must suggest English equivalent template')
  assert.doesNotMatch(clientContent, /Indonesian/, 'Prompt must not single out one native language')
})

test('Desktop side panel and session summary components exist', () => {
  const sidePanel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  const chatPage = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const summary = readFileSync('app/components/chat/SessionSummaryModal.vue', 'utf8')

  // Tahap1: ChatPage owns responsive visibility (desktop hidden xl:flex wrapper + mobile bottom sheet)
  assert.match(chatPage, /hidden xl:flex/, 'ChatPage must hide desktop panel below xl')
  assert.match(chatPage, /bottom sheet|bottom-sheet|showMobileNotes/i, 'ChatPage must provide mobile bottom-sheet for Live Notes')
  assert.match(summary, /Sentences Spoken/, 'Summary modal must display sentences spoken')
  assert.match(summary, /Corrections Made/, 'Summary modal must display corrections count')
  assert.match(summary, /Practice These Again/, 'Summary modal must provide "Practice These Again" action')
})

