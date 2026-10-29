import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Bottom voice controls match reference design', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')
  const inputBarContent = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // Helper text
  assert.match(
    chatPageContent + inputBarContent,
    /Hold Space or tap to talk/,
    'Must display exact helper text "Hold Space or tap to talk"'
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

