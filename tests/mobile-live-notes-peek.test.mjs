// Mobile Live Notes peek (Task 1): bubble shows BETTER inline, collapsed by
// default; correction stays visible while the hint panel is open.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const chat = () => readFileSync('app/components/chat/ChatStream.vue', 'utf8')
const page = () => readFileSync('app/components/chat/ChatPage.vue', 'utf8')

test('bubble peek shows the fixed sentence inline, collapsed by default', () => {
  const c = chat()
  assert.match(c, /expandedPeekId/, 'bubble tracks which peek is open')
  assert.match(c, /togglePeek|isPeekOpen/, 'bubble can toggle the peek')
  assert.match(c, /correctedSegments/, 'peek renders the corrected sentence')
  assert.match(c, /aria-expanded/, 'peek toggle exposes expanded state')
  assert.doesNotMatch(c, /notes\.better/, 'peek has no BETTER label')
  assert.match(c, /emit\('seek-correction', msg\.id\)/, 'fixed sentence seeks the correction')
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

test('opening the sheet covers the hint without dismissing it', () => {
  const p = page()
  const openUnified = p.match(/const openUnifiedSheet[\s\S]{0,700}/)
  assert.ok(openUnified, 'openUnifiedSheet exists')
  assert.ok(openUnified[0].includes('showMobileNotes.value = true'), 'sheet opens via showMobileNotes')
  // The backdrop covers the live hint while the sheet is open. Dismissing it
  // here brought the ask-for-hint pill back after closing Live Notes instead
  // of the hint the learner was reading.
  assert.doesNotMatch(openUnified[0], /dismissHelp\(\)/, 'opening the sheet keeps the live hint')
  assert.match(p, /@dismiss="dismissHelp"/, 'the learner can still dismiss the hint by hand')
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
  assert.match(c, /fixCountLabel/, 'peek uses the short fix label via i18n')
  assert.doesNotMatch(c, /Detail in Live Notes/, 'detail link is not hardcoded')
})

// --- Drag-to-minimize 3-stop sheet + quiet bubble ---------------------------

test('sheet supports peek/half/full stops with drag snapping', () => {
  const p = page()
  assert.match(p, /sheetStop/, 'sheet tracks its stop (peek/half/full)')
  assert.match(p, /sheetTranslateY|sheetDragY/, 'sheet follows the drag offset')
  assert.match(p, /snapSheet|snapToStop/, 'sheet snaps to the nearest stop on release')
  assert.match(p, /cubic-bezier|spring|transition/, 'sheet animates with a spring easing')
  assert.match(p, /sheetBackdropOpacity|backdropOpacity/, 'backdrop fades with the sheet fraction')
})

test('sheet stop state is declared before its first use (no TDZ)', () => {
  const src = page()
  const decl = src.indexOf("const sheetStop = ref<SheetStop>('half')")
  assert.ok(decl !== -1, 'sheetStop is declared')
  for (const use of ['sheetStop.value = stop', 'watch([showMobileNotes, sheetStop]']) {
    const idx = src.indexOf(use)
    assert.ok(idx !== -1, 'sheet uses ' + use)
    assert.ok(decl < idx, 'sheetStop declared before ' + use)
  }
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

test('bubble toggle is a tiny chevron, not a pill button', () => {
  const c = chat()
  const chipBlock = c.match(/correction-toggle[\s\S]{0,1200}/)
  assert.ok(chipBlock, 'toggle block exists')
  assert.doesNotMatch(chipBlock[0], /formatCategoryChip/, 'toggle shows no category name')
  assert.doesNotMatch(chipBlock[0], /correction-chip/, 'toggle shows no pill label span')
  assert.match(chipBlock[0], /rotate-90|rotate-180/, 'chevron rotates when peek opens')
  assert.match(chipBlock[0], /w-3.5 h-3.5/, 'toggle is a tiny arrow, not a big pill')
})

test('peek shows the fixed sentence as the link, no extra labels', () => {
  const c = chat()
  assert.doesNotMatch(c, /notes\.better/, 'peek has no BETTER label')
  assert.doesNotMatch(c, /notes\.detailLink/, 'peek has no separate detail link')
  assert.match(c, /seek-correction/, 'tapping the fixed sentence seeks the correction')
})

test('peek toggle keeps an accessible hit area while staying compact inline', () => {
  const c = chat()
  const block = c.match(/class="correction-toggle[\s\S]*?<\/button>/)
  assert.ok(block, 'toggle block exists')
  assert.ok(block[0].includes('w-3.5 h-3.5'), 'visible arrow stays tiny inside the toggle')
  assert.doesNotMatch(block[0], /rounded-full/, 'toggle has no heavy pill ring')
  assert.doesNotMatch(block[0], /focus:ring/, 'toggle has no ring focus style')
  assert.match(
    c,
    /\.correction-toggle::after[\s\S]*min-width:\s*44px[\s\S]*min-height:\s*44px/,
    'toggle maintains a 44px touch cushion via ::after without inflating collapsed line height'
  )
})

test('expanded quick info uses a flush proofread seam instead of a nested card or left border', () => {
  const c = chat()
  const panel = c.match(/quick-info-panel[\s\S]{0,1100}/)
  assert.ok(panel, 'quick-info-panel exists')
  assert.match(panel[0], /border-t border-dashed/, 'uses a subtle dashed proofread seam')
  assert.doesNotMatch(panel[0], /border-l-/, 'does not use a generic left border bar')
  assert.doesNotMatch(panel[0], /bg-white\/80/, 'does not wrap quick info in an opaque nested card')
  assert.doesNotMatch(panel[0], /rounded-xl/, 'does not use nested card box radius')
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

// --- Hint sheet: minimal pill + drag twin ----------------------------------

test('hint live view is a minimal pill, detail lives in the sheet', () => {
  const h = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  assert.ok(h.includes('hint-sheet') || h.includes('hintSheet'), 'pill opens the hint sheet')
  assert.doesNotMatch(h, /max-h-\[28vh\]/, 'inline tall hint panel is gone')
})

test('hint sheet mirrors the notes sheet stops and drag', () => {
  const p = page()
  assert.match(p, /hintStop/, 'hint sheet tracks its stop')
  assert.match(p, /snapHintSheet/, 'hint sheet snaps on release')
  assert.match(p, /hintBackdropOpacity/, 'hint sheet fades its backdrop')
})

test('opening one sheet closes the other', () => {
  const p = page()
  assert.match(p, /closeHintSheet/, 'hint closer exists')
  assert.match(p, /closeMobileNotes/, 'notes closer exists')
  const openUnified = p.match(/const openUnifiedSheet[\s\S]{0,500}/)
  assert.ok(openUnified, 'openUnifiedSheet exists')
  assert.ok(openUnified[0].includes('showHintSheet.value = false'), 'opening unified folds the hint sheet')
  const openHint = p.match(/const openHintSheet[\s\S]{0,300}/)
  assert.ok(openHint, 'openHintSheet exists')
  assert.ok(openHint[0].includes('showMobileNotes.value = false'), 'opening hint folds the unified sheet')
})

test('hint sheet has one header: single bulb and single close', () => {
  const h = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  const pg = page()
  // Panel body carries no dismiss X of its own; the sheet header owns it.
  assert.doesNotMatch(h, /aria-label="Dismiss suggestions"/, 'no second dismiss X in the panel')
  // One bulb lives in the sheet header, none in the panel body.
  const sheetBulbs = (pg.match(/<span aria-hidden="true">💡<\/span>/g) || []).length
  assert.ok(sheetBulbs <= 1, 'at most one bulb in the hint sheet header')
  const panelBulbs = (h.match(/aria-hidden="true">💡</g) || []).length
  assert.equal(panelBulbs, 1, 'pill keeps its single bulb affordance')
})

test('notes sheet has one count header, no doubled corrections row', () => {
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  const pg = page()
  // Sheet header owns the count; the panel row hides in sheet mode.
  assert.ok(pg.includes('Live Notes (') || pg.includes('mobileNotesCount'), 'sheet header shows the count')
  assert.ok(pg.includes('Open Saved Corrections'), 'sheet header reaches saved list')
  const row = panel.match(/<div[^>]*class="flex items-center justify-between"[^>]*>[\s\S]{0,400}/)
  assert.ok(row && row[0].includes('hideHeader'), 'corrections/saved row is desktop-only')
})

test('unified sheet opens saved in place, no stacked modals', () => {
  const pg = page()
  assert.doesNotMatch(pg, /openSavedFromSheet/, 'old drawer handoff is gone')
  assert.ok(pg.includes("unifiedView = 'saved'"), 'bookmark opens the saved view in place')
  assert.ok(pg.includes("unifiedView === 'saved'"), 'sheet renders the saved view')
})

test('sheet header buttons do not leak touches to drag', () => {
  const pg = page()
  for (const label of ['Open Saved Corrections', 'Back to Live Notes', 'Close Saved Corrections', 'Close Hint']) {
    const i = pg.indexOf(label)
    assert.ok(i !== -1, label + ' exists')
    const open = pg.lastIndexOf('<button', i)
    assert.ok(open !== -1, label + ' sits in a button')
    const end = pg.indexOf('>', i)
    assert.ok(end !== -1, label + ' button tag closes')
    const ctx = pg.slice(open, end)
    assert.ok(ctx.includes('@touchstart.stop'), label + ' stops touchstart')
    assert.ok(ctx.includes('@click.stop'), label + ' stops click')
  }
})

test('hint pill meets the 44px touch target', () => {
  const h = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  assert.ok(h.includes('min-h-[44px]'), 'hint pill meets the 44px touch target')
})

// --- Unified sheet: notes + saved in one bottom sheet ----------------------

test('unified sheet hosts notes and saved views switched by bookmark icon', () => {
  const p = page()
  assert.match(p, /unifiedView/, 'sheet tracks which view is shown')
  assert.match(p, /openSavedSheet|openUnifiedSheet/, 'sheet can open a specific view on demand')
  assert.match(p, /Open Saved Corrections/, 'notes view reaches saved via bookmark')
  assert.match(p, /Back to Live Notes/, 'saved view returns via explicit back')
  assert.doesNotMatch(p, /openSavedFromSheet/, 'old drawer handoff is gone')
})

test('one decisive drag down closes the sheet from any stop', () => {
  const p = page()
  assert.match(p, /sheetDragStartTime/, 'drag records start time for velocity')
  assert.match(p, /Date\.now\(\)/, 'velocity is time-based')
  const snap = p.match(/const snapSheet[\s\S]{0,1400}/)
  assert.ok(snap, 'snapSheet exists')
  // Decisive close must come before any stepwise stop assignment.
  const closeIdx = snap[0].indexOf('closeMobileNotes()')
  const halfIdx = snap[0].indexOf("sheetStop.value = 'half'")
  assert.ok(closeIdx !== -1 && halfIdx !== -1, 'snap has both close and step paths')
  assert.ok(closeIdx < halfIdx, 'decisive drag closes directly instead of stepping one stop')
})

test('drag up expands the sheet toward full', () => {
  const p = page()
  // Follow stays down-only so the sheet never lifts off the bottom edge;
  // the expand decision reads the raw upward travel on release.
  assert.doesNotMatch(p, /Math\.max\(-600/, 'follow never goes negative')
  assert.ok(p.includes('const raw = ('), 'snap reads raw up-travel')
  assert.ok(p.includes("sheetStop.value = 'full'"), 'release can land on full from a drag')
})

test('mobile open-saved entries route to the unified sheet, desktop keeps drawer', () => {
  const app = readFileSync('app/pages/app.vue', 'utf8')
  assert.ok(app.includes('matchMedia') && app.includes('1280'), 'app routes saved by viewport')
  assert.ok(app.includes('openSavedSheet') || app.includes('openUnified'), 'mobile saved opens the unified sheet')
  assert.ok(app.includes('SavedCorrectionsDrawer'), 'desktop drawer stays mounted')
})
