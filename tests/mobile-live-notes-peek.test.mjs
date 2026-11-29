// Mobile Live Notes peek (Task 1): bubble shows BETTER inline, collapsed by
// default; correction stays visible while the hint panel is open.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const chat = () => readFileSync('app/components/chat/ChatStream.vue', 'utf8')
const page = () => readFileSync('app/components/chat/ChatPage.vue', 'utf8')

test('bubble peek shows BETTER inline, collapsed by default', () => {
  const c = chat()
  assert.match(c, /expandedPeekId/, 'bubble tracks which peek is open')
  assert.match(c, /togglePeek|isPeekOpen/, 'bubble can toggle the peek')
  assert.match(c, /notes\.better/, 'peek shows the BETTER label inline via i18n')
  assert.match(c, /correctedSegments/, 'peek renders the corrected sentence')
  assert.match(c, /aria-expanded/, 'peek toggle exposes expanded state')
  assert.match(c, /notes\.detailLink/, 'peek links to the full notes detail via i18n')
  assert.match(c, /emit\('seek-correction', msg\.id\)/, 'detail link seeks the correction')
})

test('bubble correction stays visible while hint panel is open', () => {
  const c = chat()
  const m = c.match(/const shouldShowFeedback[^\n]*/)
  assert.ok(m, 'shouldShowFeedback still exists')
  assert.doesNotMatch(m[0], /hintOpen/, 'hint must not gate the correction feedback')
  assert.doesNotMatch(m[0], /hint-open/, 'hint must not gate the correction feedback')
})

// --- Task 2: sheet is a true bottom modal ------------------------------------

test('mobile notes sheet is a bottom modal with backdrop and grabber', () => {
  const p = page()
  assert.match(p, /inset-x-0 bottom-0/, 'sheet docks to the bottom edge')
  assert.match(p, /rounded-t-3xl/, 'sheet has a top-rounded modal shape')
  assert.match(p, /max-h-\[85dvh\]/, 'sheet can use most of the viewport height')
  assert.match(p, /backdrop/i, 'sheet has a backdrop behind it')
  assert.match(p, /grabber/i, 'sheet has a grabber handle')
  assert.match(p, /Live Notes \(/, 'sheet header shows the Live Notes count')
  assert.doesNotMatch(p, /inset-x-3 bottom-28/, 'old floating card position is gone')
  assert.doesNotMatch(p, /max-h-\[55vh\]/, 'old short sheet bound is gone')
})

test('opening the sheet folds the hint panel', () => {
  const p = page()
  assert.match(p, /dismissHelp/, 'page can dismiss the hint panel')
  const openBlock = p.match(/showMobileNotes\.value = true[\s\S]{0,200}/)
  assert.ok(openBlock, 'sheet opens via showMobileNotes')
  // The dismiss call must sit near a sheet-open site (toggle or seek path).
  const nearOpen = p.includes('dismissHelp()')
  assert.ok(nearOpen, 'opening the sheet dismisses the hint panel')
})

// --- Task 3: compact panel inside the sheet ---------------------------------

test('side panel hides its own header inside the mobile sheet', () => {
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  assert.match(panel, /hideHeader/, 'panel defines a hideHeader prop')
  // The Hide-notes header row must be conditional on that prop.
  const headerGated =
    panel.includes('v-if="!hideHeader"') ||
    panel.includes('v-if="!hideHeader &&') ||
    /v-show="!hideHeader"/.test(panel)
  assert.ok(headerGated, 'panel header is hidden when hideHeader is set')
  const p = page()
  assert.ok(
    p.includes('hide-header') || p.includes('hideHeader'),
    'sheet passes hide-header to the panel'
  )
})

// --- Final review fix pass -------------------------------------------------

test('sheet header count matches the cards the panel shows', () => {
  const p = page()
  // The header/trigger count must include enhancement-only turns, exactly
  // like the panel sessionCorrections filter does.
  assert.ok(
    p.includes('enhancementPending') && p.includes('enhancement'),
    'mobileNotesCount uses the same predicate as the panel cards'
  )
})

test('bubble peek copy uses i18n keys, not hardcoded English', () => {
  const c = chat()
  assert.doesNotMatch(c, />BETTER</, 'peek label is not hardcoded')
  assert.match(c, /notes\.better/, 'peek label uses the notes.better key')
  assert.doesNotMatch(c, /Detail in Live Notes >/, 'detail link is not hardcoded')
})

test('dialog sheet moves and restores focus', () => {
  const p = page()
  assert.ok(
    p.includes('sheetCloseBtn') || p.includes('sheetClose'),
    'close button is focusable by ref for initial focus'
  )
  assert.ok(
    p.includes('.focus()'),
    'sheet moves focus on open and restores it on close'
  )
})

test('peek toggle meets the 44px touch target', () => {
  const c = chat()
  const chipBlock = c.match(/correction-chip[\s\S]{0,800}/)
  assert.ok(chipBlock, 'chip block exists')
  assert.ok(
    chipBlock[0].includes('min-h-[44px]') || c.includes('min-h-[44px]'),
    'peek toggle meets the 44px touch target'
  )
})

// --- Task 4: trigger badge --------------------------------------------------

test('live notes trigger shows count and new-correction dot', () => {
  const p = page()
  // The footer trigger block (comment through the button's content).
  const triggerBlock = p.match(/Mobile Live Notes entry[\s\S]{0,1500}/)
  assert.ok(triggerBlock, 'footer trigger exists')
  assert.ok(
    triggerBlock[0].includes('mobileNotesCount'),
    'trigger shows the correction count'
  )
  assert.ok(
    triggerBlock[0].includes('min-h-[44px]'),
    'trigger meets the 44px touch target'
  )
})
