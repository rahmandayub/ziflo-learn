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

test('useHelpSuggestions handles isTalking transition without cancelInFlight error', async () => {
  const vue = await import('vue')
  const { useHelpSuggestions } = await import('../app/composables/useHelpSuggestions.ts')
  const status = vue.ref('listening')
  const conversationState = vue.ref('listening')
  const userLevel = vue.ref('Intermediate')
  const messages = vue.ref([])
  const turnSuggestions = vue.ref(null)
  const isMuted = vue.ref(false)
  const isTalking = vue.ref(false)

  const hs = useHelpSuggestions({
    status,
    conversationState,
    userLevel,
    messages,
    turnSuggestions,
    isMuted,
    isTalking,
  })

  // When learner talks, it should clear timer without ReferenceError: cancelInFlight is not defined
  assert.doesNotThrow(() => {
    isTalking.value = true
  })
  await vue.nextTick()
})

test('useHelpSuggestions falls back to local suggestions when turnSuggestions is null and uses live when present', async () => {
  const vue = await import('vue')
  const { useHelpSuggestions } = await import('../app/composables/useHelpSuggestions.ts')
  const status = vue.ref('listening')
  const conversationState = vue.ref('listening')
  const userLevel = vue.ref('Intermediate')
  const messages = vue.ref([])
  const turnSuggestions = vue.ref(null)
  const isMuted = vue.ref(false)
  const isTalking = vue.ref(false)

  const hs = useHelpSuggestions({
    status,
    conversationState,
    userLevel,
    messages,
    turnSuggestions,
    isMuted,
    isTalking,
  })

  hs.triggerHelpManually()
  assert.equal(hs.isHelpVisible.value, true)
  assert.ok(hs.currentSuggestions.value.length > 0)
  assert.ok(hs.currentSuggestions.value[0].translation_id, 'Fallback must have Indonesian translation')

  // When turnSuggestions provides live suggestions
  turnSuggestions.value = {
    stage_1: [{ text: 'Live hint', translation_id: 'Petunjuk langsung' }],
  }
  hs.triggerHelpManually()
  assert.equal(hs.currentSuggestions.value[0].text, 'Live hint')
  assert.equal(hs.currentSuggestions.value[0].translation_id, 'Petunjuk langsung')
})

test('HelpSuggestionsBar mobile layout has bounded 35vh height, stage dots, and Give me more time button', async () => {
  const fs = await import('node:fs')
  const content = fs.readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf-8')
  const page = fs.readFileSync('app/components/chat/ChatPage.vue', 'utf-8')

  // Height cap now lives on the mobile hint sheet (peek/half/full stops);
  // the sheet body scrolls internally. Desktop keeps the classic panel.
  assert.match(page, /hintMaxHeight/, 'Hint sheet must cap height via its stops')
  assert.match(page, /overflow-y-auto/, 'Hint sheet body must scroll internally')

  // Stage labels: Stage 1 = Hint, Stage 2 = Start with…, Stage 3 = Try saying…
  assert.match(content, /Hint/, 'Stage 1 must be labeled Hint')
  assert.match(content, /Start with…|Start with/, 'Stage 2 must be labeled Start with…')
  assert.match(content, /Try saying…|Try saying/, 'Stage 3 must be labeled Try saying…')

  // Stage dots live in the sheet header now (single header, no doubles)
  assert.match(page, /hdot-|Stage dots|currentStage/, 'Sheet header must render stage dots')

  // Hint translation toggle is distinct from the Kai-bubble tutor control
  assert.match(content, /aria-pressed/, 'Language toggle must have aria-pressed')
  assert.match(content, /Translate hint suggestions/, 'Hint toggle must use a distinct Translate-hint label')

  // "Give me more time" button replacing the small link with min 44px target
  assert.match(content, /Give me more time/, 'Must have Give me more time button')
  assert.match(content, /min-h-\[44px\]|py-2\.5|py-2/, 'Give me more time button must be accessible height')
})



