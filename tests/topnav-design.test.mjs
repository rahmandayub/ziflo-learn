import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('TopNav header matches conversation design specification', () => {
  const content = readFileSync('app/components/chat/TopNav.vue', 'utf8')

  // Kai identity with listening dot
  assert.match(content, /Kai/, 'Must display persona name Kai')
  assert.match(content, /Listening|Ready/, 'Must display status text')
  assert.match(content, /End/, 'Must have End call action')

  // Must use illustrated avatar image instead of generic monogram
  assert.match(content, /kai-avatar/, 'TopNav must render Kai avatar image')

  // TopNav must not contain Reset or Focus buttons in main header
  assert.equal(content.includes('id="openFocusModeBtn"'), false, 'Focus button must be removed from header')
  assert.equal(content.includes('id="topResetBtn"'), false, 'Reset button must be removed from header')
})

