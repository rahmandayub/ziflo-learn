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
