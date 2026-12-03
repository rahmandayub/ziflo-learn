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
  assert.match(inputContent, /Tutor is speaking…/, 'InputBar displays "Tutor is speaking…"')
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

test('Mobile chat header collapses rare actions into a kebab menu', () => {
  const nav = readFileSync('app/components/chat/TopNav.vue', 'utf8')

  // Kebab toggle exists and is mobile-only; desktop keeps every control visible.
  assert.match(nav, /id="navMenuBtn"/, 'TopNav must expose a mobile overflow button')
  assert.match(nav, /id="navMenuBtn"[\s\S]{0,300}md:hidden/, 'overflow button must be mobile-only')

  // Settings hides below md and moves into the mobile kebab menu. Sign out is
  // kept out of the desktop bar (lives in /settings and mobile overflow) so it
  // cannot be clicked accidentally next to End session.
  assert.match(nav, /id="settingsLink"[\s\S]{0,300}hidden md:/, 'settingsLink must hide from the bar on mobile')
  assert.doesNotMatch(nav, /id="logoutBtn"/, 'desktop header bar must not expose logoutBtn next to End')
  assert.doesNotMatch(nav, /deleteAccount/i, 'the chat header must not expose account deletion')
  for (const id of ['menuSavedBtn', 'menuSettingsLink', 'menuLogoutBtn']) {
    assert.match(nav, new RegExp(`id="${id}"`), `overflow menu must contain ${id}`)
  }

  // Core session actions stay on the bar at every width.
  assert.doesNotMatch(nav, /id="topSavedBtn"[\s\S]{0,120}hidden/, 'Saved must stay on the bar')
  assert.doesNotMatch(nav, /id="hangUpBtn"[\s\S]{0,120}hidden/, 'End must stay on the bar')

  // Menu is a real menu: role, backdrop tap-out, Escape to close.
  assert.match(nav, /role="menu"/, 'overflow panel must use the menu role')
  assert.match(nav, /@keydown\.escape/, 'menu must close on Escape')

  // Identity stacks (name over status) so the status label is never
  // truncated to a fragment on narrow screens.
  assert.match(nav, /flex-col[\s\S]{0,120}md:flex-row/, 'identity must stack on mobile, row on desktop')
})

test('Backend Gemini Live prompt keeps code-switching handling language-neutral', () => {
  const clientContent = readFileSync('backend/internal/gemini/client.go', 'utf8')

  assert.match(clientContent, /Code-switching/, 'Prompt must contain code-switching instructions')
  assert.match(clientContent, /offer the " \+ langLabel \+ " equivalent/, 'Prompt must parameterize target language equivalent')
  assert.doesNotMatch(clientContent, /Indonesian/, 'Prompt must not single out one native language')
})

test('Session settings keep API key in /settings while allowing quick setup in minimal mode', () => {
  const popover = readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')

  // Behavior controls stay: mic mode, talk trigger, interruption, mute,
  // sensitivity, style suggestions, saved shortcut.
  for (const id of ['talkHoldBtn', 'talkTapBtn', 'styleToggle', 'muteToggle', 'popoverSavedBtn']) {
    assert.match(popover, new RegExp(`id="${id}"`), `session settings must keep ${id}`)
  }
  assert.match(popover, /InterruptToggle/, 'session settings must keep the interruption toggle')
  assert.match(popover, /aria-label="Mic sensitivity"/, 'session settings must keep mic sensitivity')

  // API key stays in /settings, never in session settings.
  assert.doesNotMatch(popover, /ApiKeyPanel/, 'no API key panel in session settings')
  assert.match(popover, /CharacterAccentPicker/, 'quick CharacterAccentPicker lives in minimal setup')
  assert.doesNotMatch(popover, /v-model="persona"/, 'no legacy persona picker in session settings')
  assert.doesNotMatch(popover, /v-model="voice"/, 'no voice picker in session settings')

  // ...and editable in the settings learning profile instead.
  const settings = readFileSync('app/pages/settings.vue', 'utf8')
  assert.match(settings, /v-model="level"/, '/settings must edit the level')
  assert.match(settings, /v-model:character="character"/, '/settings must edit character & accent')
  assert.match(settings, /v-model:voice="voice"/, '/settings must edit the voice')
})

test('Text mode footer is an LLM-style composer, not flanking buttons', () => {
  const bar = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // State feedback: typing must not go blind while Kai speaks or thinks.
  assert.match(bar, /id="textModeStatus"/, 'text mode must expose a status line')
  assert.match(bar, /textModeStatus/, 'status line must be reactive')
  assert.match(bar, /Kai is speaking/, 'text status must cover Kai speaking')
  assert.match(bar, /role="status"/, 'text status must be announced')

  // Composer: autogrowing textarea (Enter sends, Shift+Enter newlines).
  assert.match(bar, /<textarea[^>]*id="messageInput"/, 'composer must use a textarea')
  assert.match(bar, /@keydown\.enter\.exact/, 'plain Enter must send, Shift+Enter must break the line')
  assert.match(bar, /onDraftInput/, 'composer must autogrow with the draft')

  // Toolbar lives inside the composer box: Talk + Settings + Notes left, Send right.
  assert.match(bar, /aria-label="Switch back to voice"/, 'voice switch keeps its accessible name')
  assert.doesNotMatch(bar, /bg-white text-coral/, 'no coral mic button in text mode')
  assert.match(bar, /id="textSettingsBtn"/, 'settings stays reachable from the composer')
  assert.match(bar, /id="sendBtn"/, 'send stays in the composer')
  assert.match(bar, /id="composerNotesBtn"/, 'Live Notes trigger lives inside the keyboard composer')
  assert.match(bar, /emit\('open-notes'\)/, 'notes button emits open-notes')
  assert.match(bar, /notesBadgeText|notesCount/, 'notes button carries the correction count')

  // ChatPage routes it to the sheet toggle and drops the standalone pill in
  // text mode, freeing bubble height; voice mode keeps its pill row.
  const page = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  assert.match(page, /@open-notes="showMobileNotes \? closeMobileNotes\(\) : openMobileNotes\(\)"/, 'composer notes button toggles the sheet')
  assert.match(page, /v-if="micMode !== 'text'"/, 'standalone Live Notes pill is voice-mode only')
})

test('Desktop side panel and ChatPage responsive shells exist', () => {
  const sidePanel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  const chatPage = readFileSync('app/components/chat/ChatPage.vue', 'utf8')

  // Tahap1: ChatPage owns responsive visibility (desktop hidden xl:flex wrapper + mobile bottom sheet)
  assert.match(chatPage, /hidden xl:flex/, 'ChatPage must hide desktop panel below xl')
  assert.match(chatPage, /bottom sheet|bottom-sheet|showMobileNotes/i, 'ChatPage must provide mobile bottom-sheet for Live Notes')
})

test('Session recap is a full view, not a modal overlay', () => {
  const summary = readFileSync('app/components/chat/SessionSummaryView.vue', 'utf8')

  // Content contract (unchanged from the modal era).
  assert.match(summary, /Sentences Spoken/, 'Summary view must display sentences spoken')
  assert.match(summary, /Corrections Made/, 'Summary view must display corrections count')
  assert.match(summary, /Practice These Again/, 'Summary view must provide "Practice These Again" action')
  assert.match(summary, /practiceAgainBtn/, 'Practice-again button keeps its stable hook')

  // Full-view contract: no overlay positioning, own scroll, sticky actions.
  assert.doesNotMatch(summary, /fixed inset-0/, 'Summary must not be a fixed overlay')
  assert.doesNotMatch(summary, /aria-modal/, 'Summary must not claim modal semantics')
  assert.match(summary, /overflow-y-auto/, 'Summary content must own its scroll')
  assert.match(summary, /shrink-0[\s\S]{0,200}backdrop-blur|backdrop-blur[\s\S]{0,200}shrink-0/, 'Summary actions must be a pinned footer instead of being cut off')

  // The shell renders it as the content slot, replacing the chat while shown.
  const shell = readFileSync('app/pages/app.vue', 'utf8')
  assert.match(shell, /SessionSummaryView/, 'app shell must render the summary view')
  assert.doesNotMatch(shell, /SessionSummaryModal/, 'the modal overlay must be gone')
  assert.match(shell, /ChatPage/, 'shell must still render the chat when no recap shows')
})

