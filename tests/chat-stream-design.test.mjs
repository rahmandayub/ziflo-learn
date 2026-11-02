import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { messages } from '../app/utils/i18n.ts'

test('ChatStream matches conversation reference specifications (Tahap1)', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Sans-serif UI typography used for dialogue
  assert.match(content, /font-ui/, 'Chat bubbles must use sans-serif typography')

  // The bubble marks the learner's own wrong words (wavy underline + colour)
  // and does NOT reprint the corrected sentence: that belongs to Live Notes.
  assert.match(content, /correction-mark/, 'Bubble must mark the wrong words inline')
  assert.match(content, /text-decoration-style:\s*wavy/, 'Wrong words use a wavy underline, not colour alone')
  assert.doesNotMatch(
    content,
    /getCorrectionSegments\(msg\)\.correctedSegments/,
    'Bubble must not print the corrected sentence (panel owns it)'
  )

  // Tahap1: no duplicated yellow explanation card in bubble (lives in panel)
  assert.doesNotMatch(content, /Grammar Explanation/, 'Bubble must not duplicate full explanation')
  assert.doesNotMatch(content, /Got it - dismiss/, 'Bubble must not contain Got-it action')

  // Kai is primary: high-contrast white bubble
  assert.match(content, /bg-white/, 'Kai bubble must be high-contrast white')
})

test('Compact correction with category chip seeking panel (Tahap1)', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Compact chip + seek to panel
  assert.match(content, /category-chip|correction-chip/i, 'Must have compact category chip')
  assert.match(content, /seek-correction/, 'Corrected text must seek panel card')

  // Single transient card gating on recording/hint
  assert.match(content, /isRecording|screenState/, 'Must gate feedback while recording')
  assert.match(content, /aria-label/, 'Must keep accessible labels')
})

test('Interrupted Kai bubble carries a muted continuation caption (no new colours)', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // The data flag drives it: a restart continues the same bubble.
  assert.match(content, /msg\.interrupted/, 'Caption must key off the interrupted flag')
  // Copy through the catalogue, never hardcoded in the template.
  assert.match(content, /t\('chat\.interruptedContinued'\)/, 'Caption copy must resolve via t()')
  assert.doesNotMatch(content, />Interrupted/, 'Caption must not hardcode the sentence')
  // Subtle by construction: existing muted token, no new colour or layout.
  assert.match(content, /text-ink-muted/, 'Caption must reuse the muted ink token')
  assert.match(content, /text-xs/, 'Caption must be smaller than bubble text')
  // Screen-reader context for the cut.
  assert.match(content, /aria-label/, 'Caption must keep an accessible label')
  // Catalogue entry exists and reads as a cut marker, not an error.
  assert.ok(messages['chat.interruptedContinued'], 'missing catalogue entry: chat.interruptedContinued')
  assert.match(messages['chat.interruptedContinued'], /[Ii]nterrupt/, 'caption must name the interruption')
})
