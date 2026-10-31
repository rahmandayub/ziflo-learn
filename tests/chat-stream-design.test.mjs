import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('ChatStream matches conversation reference specifications', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Sans-serif UI typography used for dialogue
  assert.match(content, /font-ui/, 'Chat bubbles must use sans-serif typography')

  // Correction markup support: strikethrough for superseded word and bold green for corrected replacement
  assert.match(content, /line-through|correction-muted/, 'Must have strikethrough for superseded word')
  assert.match(content, /text-emerald-700|text-success/, 'Must have success-green text for corrected replacement')

  // Subtle tinted section with divider inside correction bubble
  assert.match(content, /bg-amber-50|bg-\[#FFFBF0\]|bg-yellow-soft/, 'Must have warm subtle tinted feedback section')

  // No replay/speaker control in Kai bubbles: audio is voice-first and continuous
  assert.doesNotMatch(content, /speaker|audio|replay/i, 'Kai bubbles must not carry a replay control')
})

test('Grammar tip is integrated inside the user bubble with accessible actions and accordion', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // The tip must NOT be a separate detached bg-yellow block outside the bubble
  assert.equal(
    content.includes('bg-yellow text-ink px-3.5 py-2 rounded-2xl'),
    false,
    'Must not have detached loud yellow tip chip'
  )

  // Tip is rendered inside the user message bubble
  assert.match(content, /:id="[^"]*msg\.id[^"]*"[\s\S]*tip-exp-/, 'Tip must be nested inside the user message container')
  assert.match(content, /aria-controls="['"]?tip-exp-/, 'Tip must have accordion controller for explanation')

  assert.match(content, /aria-expanded/, 'Tip accordion must announce state with aria-expanded')

  // Tip buttons must have min 44px hit area
  assert.match(content, /min-h-\[44px\]/, 'Tip action buttons must have min 44px hit target')

  // Auto-collapse older tips on new correction
  assert.match(content, /autoCollapseOlderTips|collapseOlderTips/, 'ChatStream must auto-collapse older tips when new correction arrives')
})



