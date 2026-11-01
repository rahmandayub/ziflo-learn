// tests/analysis-parser-validator.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  parseAndValidateAnalysis,
  isMetaUtterance,
  splitFullCorrection,
  validateStage1Suggestion,
} from '../app/utils/analysisValidator.ts'

test('isMetaUtterance detects learner meta/help utterances', () => {
  assert.equal(isMetaUtterance("I'm still stuck"), true)
  assert.equal(isMetaUtterance("I don't know"), true)
  assert.equal(isMetaUtterance("can you repeat?"), true)
  assert.equal(isMetaUtterance("What does that mean?"), true)
  assert.equal(isMetaUtterance("Hold on, I am thinking"), true)
  
  // Real language practice answers are not meta utterances
  assert.equal(isMetaUtterance("I usually night owl, but I'm enjoying must be a morning person."), false)
  assert.equal(isMetaUtterance("Yesterday I went to school."), false)
  assert.equal(isMetaUtterance("I like coffee."), false)
})

test('parseAndValidateAnalysis normalizes meta utterances to not_applicable', () => {
  const result = parseAndValidateAnalysis(
    {
      status: 'correct',
      original: "I'm still stuck",
      corrected_full: "I'm still stuck",
      errors: [],
    },
    "I'm still stuck"
  )

  assert.ok(result)
  assert.equal(result.status, 'not_applicable')
  assert.equal(result.errors.length, 0)
})

test('parseAndValidateAnalysis correctly parses valid multi-error sentence', () => {
  const raw = {
    status: 'corrected',
    original: "I usually night owl, but I'm enjoying must be a morning person.",
    corrected_full: "I am usually a night owl, but I'm enjoying being a morning person.",
    errors: [
      {
        span_original: 'I usually night owl',
        span_corrected: 'I am usually a night owl',
        category: 'missing_verb',
        rule: "Use 'am a' after 'I' to describe identity or a habit with a noun like 'night owl'.",
        example_correct: 'I am usually a night owl.',
        example_incorrect: 'I usually night owl.',
        rule_id_hint: "Gunakan 'am a' sebelum 'night owl' untuk mendeskripsikan kebiasaan/identitas.",
      },
      {
        span_original: 'enjoying must be a morning person',
        span_corrected: 'enjoying being a morning person',
        category: 'verb_form',
        rule: "Use 'being' after 'enjoy' because the verb enjoy takes a gerund.",
        example_correct: "I'm enjoying being a morning person.",
        example_incorrect: "I'm enjoying must be a morning person.",
        rule_id_hint: "Gunakan 'being' setelah 'enjoy' karena enjoy diikuti kata kerja bentuk gerund (-ing).",
      },
    ],
  }

  const result = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(result)
  assert.equal(result.status, 'corrected')
  assert.equal(result.corrected_full, "I am usually a night owl, but I'm enjoying being a morning person.")
  assert.equal(result.errors.length, 2)
  // Tahap-2: legacy missing_verb normalizes to missing_word.
  assert.equal(result.errors[0].category, 'missing_word')
  assert.equal(result.errors[1].category, 'verb_form')
})

test('parseAndValidateAnalysis sets status to correct if corrected_full equals original', () => {
  const raw = {
    status: 'corrected',
    original: 'I like drinking coffee in the morning.',
    corrected_full: 'I like drinking coffee in the morning.',
    errors: [],
  }

  const result = parseAndValidateAnalysis(raw, raw.original)
  assert.ok(result)
  assert.equal(result.status, 'correct')
})

test('parseAndValidateAnalysis discards invalid payloads where errors are claimed but not reflected in corrected_full', () => {
  const raw = {
    status: 'corrected',
    original: 'I usually night owl.',
    corrected_full: 'I usually night owl.', // Contradiction: says corrected, but corrected_full is unchanged
    errors: [
      {
        span_original: 'night owl',
        span_corrected: 'a night owl',
        category: 'article',
        rule: 'Use article a before singular noun.',
        example_correct: 'a night owl',
        example_incorrect: 'night owl',
      },
    ],
  }

  const result = parseAndValidateAnalysis(raw, raw.original)
  // Contradiction must not show a broken correction
  assert.equal(result, null)
})

test('splitFullCorrection segments text and keeps punctuation attached', () => {
  const original = "I usually night owl, but I'm enjoying must be a morning person."
  const correctedFull = "I am usually a night owl, but I'm enjoying being a morning person."
  const errors = [
    {
      span_original: 'I usually night owl',
      span_corrected: 'I am usually a night owl',
      category: 'missing_verb',
      rule: 'rule',
      example_correct: '',
      example_incorrect: '',
    },
    {
      span_original: 'enjoying must be a morning person',
      span_corrected: 'enjoying being a morning person',
      category: 'verb_form',
      rule: 'rule',
      example_correct: '',
      example_incorrect: '',
    },
  ]

  const { originalSegments, correctedSegments } = splitFullCorrection(
    original,
    correctedFull,
    errors
  )

  // Verify full coverage
  const origCombined = originalSegments.map((s) => s.text).join('')
  const corrCombined = correctedSegments.map((s) => s.text).join('')
  assert.equal(origCombined, original)
  assert.equal(corrCombined, correctedFull)

  // Verify that error spans are identified
  const originalErrors = originalSegments.filter((s) => s.isError)
  assert.equal(originalErrors.length, 2)
  assert.equal(originalErrors[0].text, 'I usually night owl')
  assert.equal(originalErrors[1].text, 'enjoying must be a morning person')

  // Verify that corrected spans are identified
  const correctedChanges = correctedSegments.filter((s) => s.isChanged)
  assert.equal(correctedChanges.length, 2)
  assert.equal(correctedChanges[0].text, 'I am usually a night owl')
  assert.equal(correctedChanges[1].text, 'enjoying being a morning person')

  // Punctuation check: period '.' at end of sentence is not detached
  assert.ok(!origCombined.includes('person .'))
  assert.ok(!corrCombined.includes('person .'))
  assert.ok(corrCombined.endsWith('morning person.'))
})

test('splitFullCorrection preserves full prefix and suffix when original and corrected_full differ at edges', () => {
  const original = 'I prefer spending my time indoor'
  const correctedFull = 'I prefer spending my time indoors.'
  const errors = [
    {
      span_original: 'indoor',
      span_corrected: 'indoors',
      category: 'word_choice',
      rule: "'indoors' is an adverb (stay indoors); 'indoor' is an adjective that comes before a noun (indoor activities).",
      example_correct: 'stay indoors',
      example_incorrect: 'stay indoor',
    },
  ]

  const { originalSegments, correctedSegments } = splitFullCorrection(
    original,
    correctedFull,
    errors
  )

  const origCombined = originalSegments.map((s) => s.text).join('')
  const corrCombined = correctedSegments.map((s) => s.text).join('')

  assert.equal(origCombined, original, 'Full original transcript must be preserved without prefix truncation')
  assert.equal(corrCombined, correctedFull, 'Full corrected sentence must be preserved without truncation')

  // Original error span identified
  const origErr = originalSegments.find((s) => s.isError)
  assert.ok(origErr)
  assert.equal(origErr.text, 'indoor')

  // Prefix preserved in original
  const origPrefix = originalSegments.find((s) => !s.isError && s.text.includes('I prefer'))
  assert.ok(origPrefix, 'Prefix "I prefer" must be preserved in originalSegments')

  // Corrected change span identified
  const corrChange = correctedSegments.find((s) => s.isChanged)
  assert.ok(corrChange)
  assert.equal(corrChange.text, 'indoors')

  // Prefix preserved in corrected
  const corrPrefix = correctedSegments.find((s) => !s.isChanged && s.text.includes('I prefer'))
  assert.ok(corrPrefix, 'Prefix "I prefer" must be preserved in correctedSegments')
})

test('validateStage1Suggestion ensures stage 1 suggestions are hints and not quoted first-person utterances', () => {
  // Good hint: unmodified without surrounding quotes
  const hint = 'Think about activities you can do to beat the heat indoors.'
  assert.equal(validateStage1Suggestion(hint), 'Think about activities you can do to beat the heat indoors.')

  // Quoted hint: quotes stripped
  assert.equal(validateStage1Suggestion('"Consider talking about your favorite books"'), 'Consider talking about your favorite books')

  // First-person quoted sentence: transformed into a suggestion hint
  assert.equal(
    validateStage1Suggestion('"I usually prefer coffee in the morning"'),
    'You could mention: preferring coffee in the morning'
  )
})



