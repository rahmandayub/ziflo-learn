import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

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
