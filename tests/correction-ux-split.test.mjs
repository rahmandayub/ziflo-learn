// Chat / Live Notes split, contrast and interaction (P1, P2, P3).
//
// The two areas must never print the same thing: the bubble is a light
// indicator, the panel is the explanation. These tests also pin the contrast
// and layout rules that are easy to regress with a class rename.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const chat = () => readFileSync('app/components/chat/ChatStream.vue', 'utf8')
const panel = () => readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
const page = () => readFileSync('app/components/chat/ChatPage.vue', 'utf8')
const hint = () => readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')

// --- P1: no duplicated content ---------------------------------------------

test('chat bubble shows the sentence and a chip; panel shows the corrected sentence', () => {
  const c = chat()
  // Bubble: original sentence only, with marked errors and a count chip.
  // The corrected sentence may appear inline, but only inside the collapsed-by-
  // default peek block (isPeekOpen / expandedPeekId): the fixed sentence
  // itself is the link, with no label above it.
  assert.match(c, /getCorrectionSegments\(msg\)\.originalSegments/, 'bubble renders the learner sentence')
  assert.match(c, /isPeekOpen|expandedPeekId/, 'inline correction lives behind a peek toggle')
  assert.doesNotMatch(c, /notes\.better/, 'peek has no BETTER label')
  assert.doesNotMatch(c, /notes\.why/, 'bubble must not carry the explanation')
  assert.doesNotMatch(c, /getRule\(/, 'bubble must not render the rule')
  assert.doesNotMatch(c, /notes\.why/, 'bubble must not carry the explanation')
  assert.doesNotMatch(c, /getRule\(/, 'bubble must not render the rule')

  const p = panel()
  assert.match(p, /notes\.youSaid/, 'panel shows the original sentence')
  assert.match(p, /notes\.better/, 'panel shows the corrected sentence')
  assert.match(p, /notes\.why/, 'panel owns the explanation')
})

test('the bubble chip is quiet: count only, no category', () => {
  const c = chat()
  assert.match(c, /fixCountLabel/, 'chip shows the short fix label')
  assert.doesNotMatch(c, /formatCategoryChip\(msg\)/, 'chip does not name the category')
})

// --- P1: cross-highlight ---------------------------------------------------

test('clicking a bubble chip focuses the panel card, both directions hover', () => {
  const c = chat()
  const p = panel()
  const pg = page()

  assert.match(c, /emit\('seek-correction', msg\.id\)/, 'chip seeks the panel card')
  assert.match(c, /@mouseenter="emit\('hover-correction', msg\.id\)"/, 'bubble hover reports its turn')
  assert.match(p, /@mouseenter="emit\('hover-correction', msg\.id\)"/, 'panel hover reports its turn')
  assert.match(pg, /hoveredTurnId/, 'page holds the shared hover state')
  assert.match(pg, /:hovered-turn-id="hoveredTurnId"/, 'panel receives the hovered turn')
})

test('seeking a correction opens the mobile notes sheet before scrolling', () => {
  const pg = page()
  assert.match(pg, /showMobileNotes\.value = true/, 'mobile sheet must open so the card exists')
  assert.match(pg, /nextTick\(/, 'scroll must wait for the card to render')
})

// --- P1: Why? default state ------------------------------------------------

test('the newest correction has Why? open; older ones collapse', () => {
  const p = panel()
  assert.match(p, /newestCorrectionId/, 'panel tracks the newest correction')
  assert.match(p, /isWhyOpen/, 'panel derives the default open state')
  assert.match(
    p,
    /msg\.id === newestCorrectionId\.value/,
    'only the newest card opens by default'
  )
})

// --- P2: visual ------------------------------------------------------------

test('user bubble is visually distinct from Kai, not just by position', () => {
  const c = chat()
  assert.match(c, /bg-coral-soft/, 'user bubble has its own warm surface')
  assert.match(c, /border-coral/, 'user bubble carries a coral accent')
  // Kai stays the high-contrast white primary.
  assert.match(c, /bg-white text-ink/, 'Kai bubble stays white and primary')
})

test('user bubble follows its content with a floor width and generous padding', () => {
  const c = chat()
  assert.match(c, /w-fit/, 'bubble sizes to its content')
  assert.match(c, /min-w-\[8\.5rem\]/, 'short replies keep a comfortable minimum width')
  assert.match(c, /px-4 py-3 sm:px-5 sm:py-3\.5/, 'bubble keeps generous padding')
})

test('correction text meets AA contrast and is not colour-only', () => {
  const c = chat()
  // Wavy underline + colour: colour alone would fail WCAG 1.4.1.
  assert.match(c, /text-decoration-style:\s*wavy/, 'wrong words are marked with a wavy underline')
  assert.match(c, /color:\s*#a82a15/, 'wrong-word colour is dark enough for AA on coral-soft')
  assert.match(c, /decoration-color:\s*#c2331c/, 'underline colour meets AA on coral-soft')
})

test('"Looks good" and toggle chevron use AA-strength colours', () => {
  const c = chat()
  assert.match(c, /text-emerald-800/, 'Looks good uses a darker green')
  assert.match(c, /border-emerald-300/, 'Looks good badge has a visible border')
  assert.match(c, /correction-toggle/, 'peek uses a chevron toggle, not a pill chip')
  assert.match(c, /hover:text-coral/, 'toggle hover keeps coral affordance')

  const p = panel()
  assert.match(p, /text-rose-900/, 'struck words use a dark rose')
  assert.match(p, /text-emerald-900/, 'corrected words use a dark green')
})

test('wide screens tighten the chat/notes gap and widen at 1920px', () => {
  const pg = page()
  assert.match(pg, /@media \(min-width: 1280px\)/, 'gap is trimmed at the panel breakpoint')
  assert.match(pg, /margin-left: -1rem/, 'the empty gutter between the columns is removed')
  assert.match(pg, /@media \(min-width: 1920px\)/, 'very wide screens get their own rule')
  assert.match(pg, /max-width: 860px/, 'chat column widens instead of leaving a void')
})

test('mobile still gets a bottom sheet, not a squeezed side panel', () => {
  const pg = page()
  assert.match(pg, /bottom sheet/i, 'mobile notes remain a bottom sheet')
  assert.match(pg, /inset-x-0 bottom-0/, 'sheet docks to the bottom edge')
  assert.match(pg, /max-h-\[85dvh\]/, 'the sheet stays bounded so the chat is usable')
  // The sheet scrolls its own body, so the header/close never covers content.
  assert.match(pg, /flex-1 min-h-0 overflow-y-auto/, 'the sheet body scrolls on its own')
  assert.match(pg, /Close Live Notes/, 'the sheet has its own header close')
})
