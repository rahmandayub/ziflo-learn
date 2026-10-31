import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('useLiveSession declares aiTurnActive as a reactive ref', () => {
  const content = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // aiTurnActive must be a reactive ref, NOT a plain local variable let aiTurnActive = false
  assert.equal(
    content.includes('let aiTurnActive = false'),
    false,
    'aiTurnActive must not be a plain non-reactive variable let aiTurnActive = false'
  )
  assert.match(
    content,
    /const aiTurnActive = ref\(false\)/,
    'aiTurnActive must be declared as a reactive ref: const aiTurnActive = ref(false)'
  )

  // Computed status must read aiTurnActive.value
  assert.match(
    content,
    /player\.isPlaying\.value\s*\|\|\s*aiTurnActive\.value/,
    'currentStatus and conversationState must access aiTurnActive.value for reactivity tracking'
  )
})

test('useLiveSession implements playout drain watcher and gap timer', () => {
  const content = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // Watcher on player.isPlaying to handle queue drain without sticking
  assert.match(
    content,
    /watch\(player\.isPlaying/,
    'useLiveSession must watch player.isPlaying to detect playout queue drain'
  )

  // When player.isPlaying becomes false and expectingMoreChunks is false (e.g. turn_complete arrived),
  // aiTurnActive must be reset immediately
  assert.match(
    content,
    /aiTurnActive\.value\s*=\s*false/,
    'aiTurnActive must be reset when playout drains'
  )

  // Inter-chunk gap fallback timer to bridge network jitter without permanent lockup
  assert.match(
    content,
    /aiGapTimer/,
    'useLiveSession must manage an aiGapTimer to prevent infinite speaking states'
  )
})

test('useAudioPlayer implements playout clock watchdog against stuck isPlaying state', () => {
  const content = readFileSync('app/composables/useAudioPlayer.ts', 'utf8')

  // Watchdog checking audioContext.currentTime vs nextPlayTime
  assert.match(
    content,
    /nextPlayTime.*audioContext\.currentTime/,
    'useAudioPlayer must have a watchdog checking currentTime against nextPlayTime'
  )
})

