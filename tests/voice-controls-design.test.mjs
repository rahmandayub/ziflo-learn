import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Bottom voice controls match reference design', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // Helper text (PTT hold-to-talk: tap alone does not send)
  assert.match(
    chatPageContent + inputBarContent,
    /Hold Space to talk/,
    'Must display exact helper text "Hold Space to talk"'
  )

  // Mic button styling: coral color and circular dimensions
  assert.match(
    inputBarContent,
    /bg-coral|bg-\[#FF654A\]/,
    'Microphone button must use coral background #FF654A'
  )

  // Keyboard toggle button
  assert.match(
    inputBarContent,
    /keyboard|Switch to typing/i,
    'Must have keyboard toggle button'
  )

  // Waveform bars
  assert.match(
    inputBarContent,
    /waveform|audio-bar/i,
    'Must have reactive waveform visualization'
  )
})

test('Voice controls adapt helper text for touch devices and respect safe-area', () => {
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // Touch helper text (press-and-hold, not tap)
  assert.match(
    inputBarContent,
    /Hold mic to talk/,
    'Must display "Hold mic to talk" on touch devices'
  )

  // Safe area bottom inset
  assert.match(
    inputBarContent,
    /safe-area-inset-bottom/,
    'InputBar must respect safe-area-inset-bottom'
  )
})

