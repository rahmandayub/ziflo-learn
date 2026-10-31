import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('ChatStream matches conversation reference specifications (Tahap1)', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Sans-serif UI typography used for dialogue
  assert.match(content, /font-ui/, 'Chat bubbles must use sans-serif typography')

  // Correction markup support: strikethrough for superseded word and bold green for corrected replacement
  assert.match(content, /line-through|correction-muted/, 'Must have strikethrough for superseded word')
  assert.match(content, /text-emerald-700|text-success/, 'Must have success-green text for corrected replacement')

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
