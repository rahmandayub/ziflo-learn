import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('TopNav header matches conversation design specification', () => {
  const content = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const screenState = readFileSync('app/composables/useScreenState.ts', 'utf8')

  // Kai identity with listening dot (labels live in single-source screenState)
  assert.match(content, /Kai/, 'Must display persona name Kai')
  assert.match(content + screenState, /Listening|Ready/, 'Must display status text')
  assert.match(content, /useScreenState|statusLabel/, 'TopNav must consume single-source status')
  assert.match(content, /End/, 'Must have End call action')

  // Must use illustrated avatar image instead of generic monogram
  assert.match(content, /kai-avatar/, 'TopNav must render Kai avatar image')

  // TopNav must not contain Reset or Focus buttons in main header
  assert.equal(content.includes('id="openFocusModeBtn"'), false, 'Focus button must be removed from header')
  assert.equal(content.includes('id="topResetBtn"'), false, 'Reset button must be removed from header')
})

test('TopNav mobile view enforces 2-zone layout, compact bookmark, and safe area insets', () => {
  const content = readFileSync('app/components/chat/TopNav.vue', 'utf8')

  // Wordmark Ziflo hidden on mobile below md
  assert.match(content, /hidden\s+(?:sm|md):(?:inline|flex|block)[\s\S]*Ziflo/, 'Ziflo wordmark must be hidden on mobile')

  // Status text container has min-w-0 and truncate to prevent overlap
  assert.match(content, /truncate/, 'Status text must use truncate')
  assert.match(content, /min-w-0/, 'Status text container must specify min-w-0')

  // Saved button is compact 44x44 (w-11 h-11) with badge for item count
  assert.match(content, /id="topSavedBtn"[\s\S]*w-11\s+h-11/, 'Saved button must have compact 44x44px target (w-11 h-11)')
  assert.match(content, /aria-label=".*[Ss]aved corrections.*"/, 'Saved button must have accessible aria-label with item count')
  assert.match(content, /9\+/, 'Saved button badge must cap display at 9+')

  // Safe area inset top support
  assert.match(content, /safe-area-inset-top/, 'TopNav must respect env(safe-area-inset-top)')
})


