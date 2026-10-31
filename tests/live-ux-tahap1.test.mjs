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

// Item 4: compact hint anchored above mic with 24px spacing
test('Hint is compact button anchored above mic with spacing', () => {
  const help = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  const page = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const input = readFileSync('app/components/chat/InputBar.vue', 'utf8')
  const all = help + page + input
  assert.match(all, /Hint/, 'must have compact Hint button')
  assert.match(all, /mb-6|mt-6|gap-6|24px|space.*24/, 'hint panel must keep >=24px spacing from mic (mb-6 etc)')
  assert.match(all, /More help/, 'must keep More help label')
  assert.match(all, /Give me more time/, 'must keep Give me more time label')
  assert.match(all, /title=.*(more|time|help)/i, 'hint actions must have tooltips')
})

// Item 6: translate labeled
test('Translate control is labeled with tooltip and active state', () => {
  const help = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  assert.match(help, /Terjemahkan/, 'must use Terjemahkan label, not bare ID')
  assert.match(help, /Translate tutor/, 'must have Translate tooltip')
  assert.match(help, /aria-pressed/, 'must show active/selected state')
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
