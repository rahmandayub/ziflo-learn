import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('useLiveSession defines vocal speech threshold and AI waiting watchdog', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  // Vocal speech threshold distinct from ambient gate
  assert.match(
    code,
    /export const MIN_SPEECH_RMS\s*=\s*0\.0[2-4]/,
    'useLiveSession must export MIN_SPEECH_RMS between 0.02 and 0.04 for speech energy qualification'
  )

  // Voice accumulation requires vocal speech energy
  assert.match(
    code,
    /rms\s*>=\s*MIN_SPEECH_RMS/,
    'PTT chunk voiced count must require rms >= MIN_SPEECH_RMS'
  )

  // AI response timeout watchdog to prevent stuck thinking state
  assert.match(
    code,
    /waitingAiTimer/,
    'useLiveSession must manage a waitingAiTimer to self-heal stuck isWaitingAi states'
  )
})

test('useLiveSession resets isWaitingAi cleanly on cancelled PTT release', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  assert.match(
    code,
    /if\s*\(\s*pttVoicedCount\s*<\s*MIN_PTT_VOICED_CHUNKS\s*\)\s*\{[\s\S]*?isWaitingAi\.value\s*=\s*false/,
    'Cancelling PTT release without sustained voice must explicitly ensure isWaitingAi is false'
  )
})

test('InputBar replaces mechanical waveform and spinner with water ripples and micro-pulse', () => {
  const content = readFileSync('app/components/chat/InputBar.vue', 'utf8')

  // No rotating spinner SVG in mic button
  assert.equal(
    content.includes('animate-spin'),
    false,
    'InputBar must not contain animate-spin mechanical spinner in mic controls'
  )

  // Circular ripple water effect elements present
  assert.match(
    content,
    /ripple-ring|water-ripple|animate-ripple/i,
    'InputBar must render organic circular water ripple layers'
  )

  // Micro-pulse processing state present
  assert.match(
    content,
    /micro-pulse|animate-pulse.*border|pulse/i,
    'InputBar must apply micro-pulse styling during thinking'
  )

  // Retains semantic waveform token for test suite compatibility
  assert.match(
    content,
    /waveform|audio-bar/i,
    'InputBar must maintain waveform/audio-bar semantic marker'
  )
})
