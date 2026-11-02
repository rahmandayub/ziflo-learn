// Headphones hint: one line of copy near the Interrupt toggle, dismissible
// and shown once per device. Copy lives in the catalogue, never in markup.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { messages } from '../app/utils/i18n.ts'

test('Interrupt toggle carries a once-per-device headphones hint', () => {
  const content = readFileSync('app/components/chat/InterruptToggle.vue', 'utf8')

  // Copy through the catalogue, never hardcoded in the template.
  assert.match(content, /t\('headphones\.hint'\)/, 'hint copy must resolve via t()')
  assert.doesNotMatch(content, />Tip: wearing headphones/, 'hint must not hardcode the sentence')
  // Shown once per device, with a way to dismiss it.
  assert.match(content, /localStorage/, 'hint must persist its dismissed state on the device')
  assert.match(content, /dismiss/i, 'hint must be dismissible')
  assert.match(content, /aria-label/, 'dismiss control must keep an accessible label')
  // Catalogue entries exist.
  assert.ok(messages['headphones.hint'], 'missing catalogue entry: headphones.hint')
  assert.ok(messages['headphones.dismiss'], 'missing catalogue entry: headphones.dismiss')
  assert.match(messages['headphones.hint'], /headphones/i, 'hint must name headphones')
})
