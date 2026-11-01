// Hint budget and personalisation (P3.14, P3.15).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const hint = () => readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
const panel = () => readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

// --- P3: hint budget -------------------------------------------------------

test('the Hint control shows how many are left and disables when spent', () => {
  const h = hint()
  assert.match(h, /hintsRemaining/, 'hint button shows the remaining count')
  assert.match(h, /:disabled="hintsExhausted"/, 'hint button disables when the budget is spent')
  assert.match(h, /hint\.exhaustedTitle/, 'the reason is stated, not implied')
})

test('manual hints are bounded per session and never counted twice', () => {
  const src = readFileSync('app/composables/useHelpSuggestions.ts', 'utf8')
  assert.match(src, /MAX_MANUAL_HINTS/, 'the budget is a named constant')
  assert.match(src, /if \(hintsExhausted\.value\) return/, 'an exhausted budget stops new hints')
  // The automatic timer path must not consume the budget.
  const timerBlock = src.slice(src.indexOf('timerId = setTimeout'), src.indexOf('// Watch conversationState'))
  assert.doesNotMatch(timerBlock, /hintsRemaining\.value -=/, 'timer suggestions do not spend the budget')
})

// --- P3: personalisation ---------------------------------------------------

test('a repeated category is called out with one extra example', () => {
  const p = panel()
  assert.match(p, /repeatNote\(msg\)/, 'panel shows a repeat marker')
  assert.match(p, /notes\.anotherExample/, 'panel adds a second correct example')
  assert.match(p, /getExtraExample\(msg\)/, 'the extra example is a different sentence')
})
