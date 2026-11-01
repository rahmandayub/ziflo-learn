// Speech mode defaults (P3.13).
//
// Hands-free must be the default on a phone and push-to-talk on desktop, and a
// stored preference must never be able to trap a user in typing mode.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  defaultMicMode,
  isTouchFirstEnvironment,
  micModeDescription,
} from '../app/utils/micModePreference.ts'

test('touch devices default to hands-free', () => {
  assert.equal(defaultMicMode({ coarsePointer: true, maxTouchPoints: 5 }), 'open_mic')
  assert.equal(defaultMicMode({ maxTouchPoints: 2 }), 'open_mic')
})

test('desktop defaults to push-to-talk', () => {
  assert.equal(defaultMicMode({ coarsePointer: false, maxTouchPoints: 0 }), 'push_to_talk')
  assert.equal(defaultMicMode({}), 'push_to_talk')
})

test('an explicit stored voice mode wins over the device default', () => {
  assert.equal(defaultMicMode({ coarsePointer: true, stored: 'push_to_talk' }), 'push_to_talk')
  assert.equal(defaultMicMode({ coarsePointer: false, stored: 'open_mic' }), 'open_mic')
})

test('a stored text mode can never become the default', () => {
  assert.notEqual(defaultMicMode({ coarsePointer: true, stored: 'text' }), 'text')
  assert.notEqual(defaultMicMode({ coarsePointer: false, stored: 'text' }), 'text')
})

test('touch detection accepts either signal', () => {
  assert.equal(isTouchFirstEnvironment({ coarsePointer: true }), true)
  assert.equal(isTouchFirstEnvironment({ maxTouchPoints: 1 }), true)
  assert.equal(isTouchFirstEnvironment({}), false)
})

test('each mode explains itself where it is chosen', () => {
  assert.match(micModeDescription('open_mic'), /Hands-free/)
  assert.match(micModeDescription('push_to_talk'), /Hold/)
  assert.match(micModeDescription('text'), /Type/)
})

test('the session persists a voice choice but never text mode', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(code, /writeStoredMicMode\(value\)/, 'an explicit mode choice must be persisted')
  const pref = readFileSync('app/utils/micModePreference.ts', 'utf8')
  assert.doesNotMatch(pref, /=== 'text'/, 'text mode must not be selectable as a default')
  // The store must drop 'text' before it reaches localStorage.
  assert.match(
    code,
    /if \(value === 'text'\) return/,
    'text mode must never be written to storage'
  )
})
