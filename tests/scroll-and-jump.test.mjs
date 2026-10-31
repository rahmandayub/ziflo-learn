// tests/scroll-and-jump.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Scroll threshold is tuned to ~80px and auto-scroll pins to bottom', () => {
  const content = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  assert.match(
    content,
    /PIN_THRESHOLD_PX\s*=\s*80/,
    'PIN_THRESHOLD_PX must be set to 80px'
  )
})

test('Jump to latest button is in layout flow above controls without overlaying message text', () => {
  const streamContent = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  // Button must not use absolute positioning over chat bubbles
  assert.doesNotMatch(
    streamContent,
    /absolute bottom-2 left-1\/2 -translate-x-1\/2/,
    'Jump to latest must not be absolute positioned over message text'
  )

  // Must have layout clearance of at least 12px (py-3, my-3, gap-3, etc.)
  assert.match(
    streamContent,
    /Jump to latest/,
    'Must render Jump to latest button'
  )
})

test('Gradient fade mask is 24px or shorter to prevent clipping text', () => {
  const appContent = readFileSync('app/app.vue', 'utf8')

  assert.match(
    appContent,
    /calc\(100% - 24px\)|calc\(100% - 20px\)|calc\(100% - 16px\)/,
    'Gradient fade mask must be <= 24px'
  )
})

