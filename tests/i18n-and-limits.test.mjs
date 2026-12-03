// Copy and thresholds live in one place (i18n + named limits).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { t, messages, LOCALES } from '../app/utils/i18n.ts'
import {
  TRANSCRIPT_SETTLE_MS,
  CORRECTION_WINDOW_MS,
  MAX_MANUAL_HINTS,
} from '../app/utils/correctionLimits.ts'
import { correctionCountLabel, repeatMarker } from '../app/utils/correctionStore.ts'

test('every new user-facing string resolves through the catalogue', () => {
  for (const key of [
    'status.ready', 'status.listening', 'status.thinking', 'status.speaking',
    'status.reconnecting', 'status.error',
    'chat.checking', 'chat.looksGood',
    'notes.youSaid', 'notes.better', 'notes.why', 'notes.anotherExample',
    'correction.count.one', 'correction.count.other',
    'correction.fix.one', 'correction.fix.other',
    'repeat.2', 'repeat.3', 'repeat.n',
    'hint.label', 'hint.exhausted', 'hint.exhaustedTitle',
    'micMode.open_mic', 'micMode.push_to_talk',
  ]) {
    assert.ok(messages[key], `missing catalogue entry: ${key}`)
  }
})

test('placeholders are filled, and unknown keys are visible rather than blank', () => {
  assert.equal(t('status.speaking', { persona: 'Elena' }), 'Elena is speaking…')
  assert.equal(t('correction.count.other', { count: 3 }), '3 corrections')
  assert.equal(t('does.not.exist'), 'does.not.exist', 'a missing key must be obvious')
  assert.equal(LOCALES.includes('en'), true)
})

test('components no longer hardcode the new copy', () => {
  const chat = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  const panel = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')
  const hint = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')

  // The literal sentences moved out; the components reference keys instead.
  for (const [file, body] of [['ChatStream', chat], ['DesktopSidePanel', panel], ['HelpSuggestionsBar', hint]]) {
    assert.match(body, /from '~\/utils\/i18n'/, `${file} must import the catalogue`)
    assert.doesNotMatch(body, />Looks good</, `${file} must not hardcode "Looks good"`)
    assert.doesNotMatch(body, />Another example</, `${file} must not hardcode "Another example"`)
    assert.doesNotMatch(body, /No hints left this session/, `${file} must not hardcode the hint copy`)
  }
})

test('the repeat marker and count label come from the catalogue', () => {
  assert.equal(correctionCountLabel(1), '1 correction')
  assert.equal(correctionCountLabel(2), '2 corrections')
  assert.equal(repeatMarker(2, 'Verb Form'), "This is the 2nd time this session you've hit Verb Form.")
  assert.equal(repeatMarker(3, 'Verb Form'), "This is the 3rd time this session you've hit Verb Form.")
  assert.equal(repeatMarker(1, 'Verb Form'), null)
})

test('the timing thresholds and hint budget are named constants with sane values', () => {
  assert.equal(typeof TRANSCRIPT_SETTLE_MS, 'number')
  assert.equal(typeof CORRECTION_WINDOW_MS, 'number')
  assert.equal(typeof MAX_MANUAL_HINTS, 'number')

  // The settle window must be shorter than the checking window, or the spinner
  // would resolve before the transcript could ever be considered final.
  assert.ok(TRANSCRIPT_SETTLE_MS < CORRECTION_WINDOW_MS)
  assert.ok(TRANSCRIPT_SETTLE_MS >= 500, 'too short a settle risks annotating a partial sentence')
  assert.ok(MAX_MANUAL_HINTS > 0 && MAX_MANUAL_HINTS <= 20)
})

test('the composable reads the shared constants instead of inlining numbers', () => {
  const store = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(store, /TRANSCRIPT_SETTLE_MS/, 'settle window must come from the shared constant')
  assert.match(store, /CORRECTION_WINDOW_MS/, 'checking window must come from the shared constant')
  assert.doesNotMatch(store, /setTimeout\([^)]*,\s*1200\)/, 'no inlined 1.2s threshold')

  const help = readFileSync('app/composables/useHelpSuggestions.ts', 'utf8')
  assert.match(help, /MAX_MANUAL_HINTS/, 'hint budget must come from the shared constant')
  assert.doesNotMatch(help, /hintsRemaining = ref\(6\)/, 'no inlined hint budget')
})

test('the landing copy lives in the catalogue, not in the components', () => {
  for (const key of [
    'landing.hero.headline', 'landing.hero.subline', 'landing.hero.cta',
    'landing.mockup.userLine', 'landing.mockup.correction', 'landing.footer',
  ]) {
    assert.ok(messages[key], `missing catalogue entry: ${key}`)
  }
  assert.equal(t('landing.hero.cta'), 'Start speaking')

  const landing = readFileSync('app/components/marketing/LandingView.vue', 'utf8')
  const mockup = readFileSync('app/components/marketing/TutorPreview.vue', 'utf8')
  assert.match(landing, /t\('landing\./, 'LandingView must read the catalogue')
  assert.match(mockup, /t\('landing\.mockup\./, 'TutorPreview must read the catalogue')
  assert.doesNotMatch(landing, /Speak English out loud/, 'the headline must not be hardcoded')
  assert.doesNotMatch(mockup, /I go to cafe yesterday/, 'the mockup line must not be hardcoded')
})

test('dropped and re-anchored corrections are logged with a reason and turn id', () => {

  const store = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(store, /info\('correction\.dropped',\s*\{[^}]*turn_id: turnId[^}]*reason: decision\.reason/s,
    'a dropped correction must record its turn id and reason')
  assert.match(store, /info\('correction\.reanchored',\s*\{[^}]*turn_id: turnId[^}]*reason: decision\.reason/s,
    'a re-anchored correction must record its turn id and reason')
  // Production-visible, not debug-only: a dropped correction is a silent outcome.
  assert.doesNotMatch(store, /debug\('correction\.dropped'/, 'drop must not be debug-only')
  assert.doesNotMatch(store, /debug\('correction\.reanchored'/, 're-anchor must not be debug-only')
})
