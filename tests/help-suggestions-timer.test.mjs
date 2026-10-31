// tests/help-suggestions-timer.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  LEVEL_TIMEOUTS,
  LEVEL_CONFIGS,
  computeHelpTimeout,
} from '../app/composables/useHelpSuggestions.ts'

test('Level timeouts and configs match product specifications', () => {
  // Beginner: ~7s, translation enabled
  assert.equal(LEVEL_TIMEOUTS.Beginner, 7000)
  assert.equal(LEVEL_CONFIGS.Beginner.hasAudio, true)
  assert.equal(LEVEL_CONFIGS.Beginner.hasTranslation, true)

  // Intermediate: ~11s
  assert.equal(LEVEL_TIMEOUTS.Intermediate, 11000)
  assert.equal(LEVEL_CONFIGS.Intermediate.hasAudio, false)

  // Advanced: ~17s
  assert.equal(LEVEL_TIMEOUTS.Advanced, 17000)
  assert.equal(LEVEL_CONFIGS.Advanced.hasTranslation, false)
})

test('computeHelpTimeout increases timeout when tryWithoutHelp is enabled', () => {
  const normal = computeHelpTimeout('Beginner', false, 0)
  const raised = computeHelpTimeout('Beginner', true, 0)

  assert.equal(normal, 7000)
  assert.ok(raised > normal, 'tryWithoutHelp must raise the timeout')
  assert.equal(raised, 13000) // 7s + 6s
})

test('computeHelpTimeout adapts to learner latency if available', () => {
  // If learner averages 8s response latency, timer adapts smoothly
  const adapted = computeHelpTimeout('Intermediate', false, 8000)
  assert.ok(adapted >= 11000, 'Adapted timeout respects learner pacing')
})

test('HelpSuggestionsBar does not display non-functional Tap to read aloud label', async () => {
  const fs = await import('node:fs')
  const content = fs.readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf-8')
  assert.equal(
    content.includes('Tap to read aloud'),
    false,
    'Static non-functional Tap to read aloud label must be removed'
  )
})

test('useHelpSuggestions does not make HTTP fetch calls and consumes live turn suggestions in-memory', async () => {
  const fs = await import('node:fs')
  const content = fs.readFileSync('app/composables/useHelpSuggestions.ts', 'utf-8')
  assert.equal(
    content.includes('/api/suggest-help'),
    false,
    'useHelpSuggestions must not call /api/suggest-help REST endpoint'
  )
  assert.equal(
    content.includes('fetch('),
    false,
    'useHelpSuggestions must not use fetch() during timer'
  )
  assert.ok(
    content.includes('turnSuggestions'),
    'useHelpSuggestions must accept turnSuggestions from Gemini Live WebSocket'
  )
})
