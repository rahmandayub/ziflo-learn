import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// Item 2: no duplicated correction in bubble
test('ChatStream bubble is compact: no Why/Save/Got-it explanation card', () => {
  const c = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  assert.doesNotMatch(c, /Got it - dismiss/, 'bubble must not contain Got-it dismiss')
  assert.doesNotMatch(c, /Grammar Explanation/, 'bubble must not contain full Grammar Explanation card')
  // Save lives in panel only — bubble must not have Save correction button
  const saveInBubble = (c.match(/Save correction for later|Remove saved correction/g) || []).length
  assert.equal(saveInBubble, 0, 'bubble must have zero Save controls')
  assert.match(c, /category|chip/i, 'bubble must show compact category chip')
  assert.match(c, /seek-correction|scrollToPanel|highlight/i, 'corrected text click must seek panel card')
})

// Item 3: AI is primary
test('Kai bubble is visually primary, user secondary, shared column', () => {
  const c = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  assert.match(c, /bg-white/, 'Kai bubble must be high-contrast white, not pale gray')
  assert.match(c, /max-w-\[680px\]|max-w-\[700px\]|max-w-\[720px\]/, 'bubbles share consistent max-width ~680-720')
})

// Item 1: recording hides transient cards
test('Recording hides corrections/tips in center', () => {
  const c = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  assert.match(c, /screenState.*recording|recording.*screenState|isRecording/, 'ChatStream must gate feedback on recording state')
  const page = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  assert.match(page, /screenState/, 'ChatPage must provide screenState')
})

// Item 4: minimal hint pill; detail lives in the drag sheet (mobile)
test('Hint is a minimal pill, detail lives in the sheet', () => {
  const help = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  const page = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const input = readFileSync('app/components/chat/InputBar.vue', 'utf8')
  const all = help + page + input
  assert.match(all, /Hint/, 'must have compact Hint button')
  assert.match(page, /hint-sheet-panel|showHintSheet/, 'hint detail must live in a mobile sheet')
  assert.match(all, /More help/, 'must keep More help label')
  assert.match(all, /Give me more time/, 'must keep Give me more time label')
  assert.match(all, /title=.*(more|time|help)/i, 'hint actions must have tooltips')
})

// Item 4b: Hint expands on tap, never an always-open large card
test('Hint is a tap-to-expand button, panel gated on visibility', () => {
  const help = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  assert.match(help, /💡/, 'must render compact Hint affordance')
  assert.match(help, /manual-trigger/, 'Hint button must expand on tap via manual-trigger')
  assert.match(help, /v-if="isVisible && suggestions\.length/, 'hint panel must render only when explicitly visible')
})

// Item 6: no translate control anywhere. The Kai bubble never had a working
// one, and the hint card's Indonesian toggle is gone too: the product is
// English-only until a language layer is designed.
test('No translate control in the Kai bubble or the hint card', () => {
  const chat = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  const help = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  // The chat translation feature is gone entirely: no button, no state, no copy.
  assert.doesNotMatch(chat, /Terjemahkan/, 'Kai bubble must not contain a Terjemahkan control')
  assert.doesNotMatch(chat, /Translate tutor/, 'Kai bubble must not contain a tutor translate tooltip')
  assert.doesNotMatch(chat, /kaiTranslated|latestKaiId|toggleKaiTranslate/, 'Kai bubble must not contain translate state')
  assert.doesNotMatch(chat, /butuh backend|akan tampil di sini/i, 'Kai bubble must not contain placeholder copy')
  assert.doesNotMatch(chat, /Translate:/, 'Kai bubble must not render a Translate: line')
  assert.doesNotMatch(chat, /nonEnglishSegment/, 'Kai bubble must not reference the dead nonEnglishSegment field')
  const session = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.doesNotMatch(session, /nonEnglishSegment/, 'ChatMsg must not carry the unused nonEnglishSegment field')
  // The Hint card must not offer a translation either.
  assert.doesNotMatch(help, /Translate tutor's message/, 'Hint card must not duplicate the tutor control')
  assert.doesNotMatch(help, /Terjemahkan/, 'Hint card must not reuse the Terjemahkan label')
  assert.doesNotMatch(help, /Translate hint/, 'Hint card must not offer a hint translation')
  assert.doesNotMatch(help, /translation_id|showIndonesian/, 'Hint card must not carry translation state')
})

// Item 8-scope (PTT captions, tap-toggle untouched): mic caption follows screenState
test('PTT mic caption: Hold to talk idle, Release to send recording, Processing', () => {
  const input = readFileSync('app/components/chat/InputBar.vue', 'utf8')
  assert.match(input, /Hold Space to talk/, 'PTT idle caption must be Hold Space to talk')
  assert.match(input, /Hold mic to talk/, 'PTT touch caption must be Hold mic to talk')
  assert.match(input, /Release to send/, 'PTT recording caption must be Release to send')
  assert.match(input, /Processing…/, 'PTT processing caption must be Processing…')
  assert.doesNotMatch(input, /or tap to talk/, 'must not promise tap-to-talk that does not exist')
})

// Items 10/11: panel single save, Why? chevron, tip integrated, original sentence
test('Live Notes panel: single save, Why chevron, original sentence, tip integrated', () => {
  const p = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  assert.match(p, /Why\?/, 'panel must have Why? toggle')
  assert.match(p, /aria-label.*Save|title.*Save/i, 'Save must be icon-only with tooltip')
  assert.match(p, /original/i, 'panel card must include original sentence')
  // No standalone tip when corrections exist — tip lives inside Why? expansion
  assert.match(p, /tip.*Why|Why.*tip|relatedTip|tipFor/i, 'speaking tip must be integrated into Why expansion')
  assert.match(p, /sessionCorrections\.length === 0/, 'standalone tip must show only when no correction relates')
})

// Item 9/12: a11y + layout
test('A11y: min sizes, aria-labels, reduced-motion, max-width', () => {
  const files = [
    readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8'),
    readFileSync('app/components/chat/ChatStream.vue', 'utf8'),
    readFileSync('app/components/chat/InputBar.vue', 'utf8'),
    readFileSync('app/components/chat/TopNav.vue', 'utf8'),
  ].join('\n')
  assert.doesNotMatch(files, /text-\[11px\]|text-\[10px\]/, 'no sub-12px text')
  assert.match(files, /aria-label/, 'icon buttons must have aria-labels')
  assert.match(files, /prefers-reduced-motion|reduced-motion/, 'must respect reduced motion')
  assert.match(files, /max-w-\[6|68|70|72/, 'chat column must be centered ~680-720px')
})
