import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('ChatStream matches conversation reference specifications', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Serif display typography used for dialogue
  assert.match(content, /font-display/, 'Chat bubbles must use display serif typography')

  // Correction markup support: strikethrough and coral annotation
  assert.match(content, /line-through|correction-muted/, 'Must have strikethrough for superseded word')
  assert.match(content, /text-coral|text-\[#FF654A\]/, 'Must have coral text for corrected replacement')

  // Feedback tip chip
  assert.match(content, /bg-yellow|bg-\[#FFE58A\]|bg-\[#FFF3C7\]/, 'Must have yellow feedback chip')

  // No replay/speaker control in Kai bubbles: audio is voice-first and continuous
  assert.doesNotMatch(content, /speaker|audio|replay/i, 'Kai bubbles must not carry a replay control')
})

