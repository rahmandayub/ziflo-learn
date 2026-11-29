// Mobile Live Notes peek (Task 1): bubble shows BETTER inline, collapsed by
// default; correction stays visible while the hint panel is open.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const chat = () => readFileSync('app/components/chat/ChatStream.vue', 'utf8')

test('bubble peek shows BETTER inline, collapsed by default', () => {
  const c = chat()
  assert.match(c, /expandedPeekId/, 'bubble tracks which peek is open')
  assert.match(c, /togglePeek|isPeekOpen/, 'bubble can toggle the peek')
  assert.match(c, /BETTER/, 'peek shows the BETTER label inline')
  assert.match(c, /correctedSegments/, 'peek renders the corrected sentence')
  assert.match(c, /aria-expanded/, 'peek toggle exposes expanded state')
  assert.match(c, /Detail in Live Notes/, 'peek links to the full notes detail')
  assert.match(c, /emit\('seek-correction', msg\.id\)/, 'detail link seeks the correction')
})

test('bubble correction stays visible while hint panel is open', () => {
  const c = chat()
  const m = c.match(/const shouldShowFeedback[^\n]*/)
  assert.ok(m, 'shouldShowFeedback still exists')
  assert.doesNotMatch(m[0], /hintOpen/, 'hint must not gate the correction feedback')
  assert.doesNotMatch(m[0], /hint-open/, 'hint must not gate the correction feedback')
})
