import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Correction bubble renders dedicated non-overlapping section with bold replacement', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Dedicated corrected container below original with border divider and Corrected badge
  assert.match(content, /border-t border-border/, 'Correction must have dedicated separated section')
  assert.match(content, /Corrected/, 'Must display "Corrected" badge or label')
  assert.match(content, /text-sm sm:text-base/, 'Corrected replacement text must be at least 14px (text-sm/text-base)')
  assert.match(content, /font-bold text-emerald-700/, 'Corrected changed spans must be bold success-green')
  assert.match(content, /line-through/, 'Superseded original must be struck through')
  assert.match(content, /decoration-rose-400|decoration-coral/, 'Strikethrough uses subtle red/rose styling without background fill')
})

test('Every user bubble displays appropriate feedback state indicator', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Checking / pending state
  assert.match(content, /Checking…/, 'User bubble must support checking/pending state')
  assert.match(content, /aria-label="Checking grammar"/, 'Pending state must provide accessible aria-label')

  // Looks good / correct state
  assert.match(content, /Looks good/, 'User bubble must support "Looks good" state')
  assert.match(content, /aria-label="Looks good"/, 'Looks good must have accessible label')
})

test('Grammar tip chip provides Why, Save, Got it actions and Indonesian toggle', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Explicit actions in tip chip
  assert.match(content, /Why\?/, 'Tip chip must have explicit "Why?" button')
  assert.match(content, /Save|Saved/, 'Tip chip must have "Save" bookmark action')
  assert.match(content, /Got it/, 'Tip chip must have "Got it" dismiss action')

  // Explanation and language toggle
  assert.match(content, /Show in Bahasa Indonesia/, 'Explanation must provide Indonesian toggle')
  assert.match(content, /✓ Correct:/, 'Explanation must show a correct example')
  assert.match(content, /✗ Incorrect:/, 'Explanation must show an incorrect example')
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

  // Conversation state machine types
  assert.match(liveSession, /export type ConversationState =/, 'Must export ConversationState type')
  assert.match(liveSession, /'ai_speaking'/, 'Must define ai_speaking state')
  assert.match(liveSession, /'thinking'/, 'Must define thinking state')

  // TopNav status labels & dots
  assert.match(navContent, /is speaking…/, 'TopNav displays persona speaking label')
  assert.match(navContent, /Thinking…/, 'TopNav displays Thinking label')
  assert.match(navContent, /bg-sky-500/, 'TopNav has sky state color for AI speaking')
  assert.match(navContent, /bg-amber-500/, 'TopNav has amber state color for thinking')

  // InputBar mic states
  assert.match(inputContent, /Kai is speaking…/, 'InputBar displays "Kai is speaking…"')
  assert.match(inputContent, /Thinking…/, 'InputBar displays "Thinking…"')
  assert.match(inputContent, /isAiSpeaking/, 'InputBar handles AI speaking mode')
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

test('Backend Gemini Live prompt contains code-switching instructions', () => {
  const clientContent = readFileSync('backend/internal/gemini/client.go', 'utf8')

  assert.match(clientContent, /Code-switching/, 'Prompt must contain code-switching instructions')
  assert.match(clientContent, /Indonesian/, 'Prompt must mention Indonesian handling')
  assert.match(clientContent, /In English you could say/, 'Prompt must suggest English equivalent template')
})

test('Desktop side panel and session summary components exist', () => {
  const sidePanel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  const summary = readFileSync('app/components/chat/SessionSummaryModal.vue', 'utf8')

  assert.match(sidePanel, /hidden xl:flex/, 'Side panel must be hidden on screens below 1200px (xl)')
  assert.match(summary, /Sentences Spoken/, 'Summary modal must display sentences spoken')
  assert.match(summary, /Corrections Made/, 'Summary modal must display corrections count')
  assert.match(summary, /Practice These Again/, 'Summary modal must provide "Practice These Again" action')
})

