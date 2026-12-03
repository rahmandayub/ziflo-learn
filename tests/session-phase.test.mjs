// Conversation phase machine (P3.12).
//
// The header must describe what is actually happening: the mic is capturing,
// Kai is thinking, Kai is speaking, or the socket is resuming. These tests pin
// the legal transitions so a render-order accident cannot reintroduce a static
// "Ready" or a Listening flash during a reconnect.
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  nextPhase,
  phaseLabel,
  phaseDot,
  phaseCaption,
  phaseToScreenState,
  LIVE_PHASES,
} from '../app/utils/sessionPhase.ts'

test('a call walks idle -> ready -> listening -> thinking -> speaking -> ready', () => {
  let p = nextPhase('idle', 'connect')
  assert.equal(p, 'ready')
  p = nextPhase(p, 'connected')
  assert.equal(p, 'ready')
  p = nextPhase(p, 'user_speech')
  assert.equal(p, 'listening')
  p = nextPhase(p, 'user_done')
  assert.equal(p, 'thinking')
  p = nextPhase(p, 'tutor_audio')
  assert.equal(p, 'speaking')
  p = nextPhase(p, 'tutor_done')
  assert.equal(p, 'ready')
})

test('barge-in moves straight from speaking to listening', () => {
  assert.equal(nextPhase('speaking', 'user_speech'), 'listening')
})

test('reconnecting is its own phase and resumes to ready', () => {
  assert.equal(nextPhase('speaking', 'reconnect'), 'reconnecting')
  assert.equal(nextPhase('reconnecting', 'connected'), 'ready')
  // A user turn can start while the socket resumes.
  assert.equal(nextPhase('reconnecting', 'user_speech'), 'listening')
})

test('reconnect never silently becomes listening without user speech', () => {
  assert.equal(nextPhase('reconnecting', 'tutor_done'), 'reconnecting')
  assert.equal(nextPhase('reconnecting', 'tutor_audio'), 'reconnecting')
})

test('thinking cannot appear before a turn exists', () => {
  assert.equal(nextPhase('ready', 'user_done'), 'ready')
  assert.equal(nextPhase('idle', 'user_done'), 'idle')
})

test('errors are terminal until reset or a new connect', () => {
  assert.equal(nextPhase('speaking', 'fail'), 'error')
  assert.equal(nextPhase('error', 'tutor_audio'), 'error')
  assert.equal(nextPhase('error', 'reset'), 'idle')
  assert.equal(nextPhase('error', 'connect'), 'ready')
})

test('every phase has a label, dot and caption', () => {
  for (const phase of ['idle', 'ready', 'listening', 'thinking', 'speaking', 'reconnecting', 'error']) {
    assert.ok(phaseLabel(phase).length > 0, `${phase} needs a label`)
    assert.ok(phaseDot(phase).length > 0, `${phase} needs a dot class`)
    assert.ok(phaseCaption(phase).length > 0, `${phase} needs a caption`)
  }
})

test('only capture and error use a red dot', () => {
  assert.match(phaseDot('listening'), /rose-600/)
  assert.match(phaseDot('error'), /rose-600/)
  for (const phase of ['ready', 'idle', 'thinking', 'speaking', 'reconnecting']) {
    assert.doesNotMatch(phaseDot(phase), /rose-600/, `${phase} must not look like an error`)
  }
})

test('labels name the persona while Kai speaks', () => {
  assert.equal(phaseLabel('speaking', 'Elena'), 'Elena is speaking…')
  assert.equal(phaseLabel('ready'), 'Ready')
  assert.equal(phaseLabel('listening'), 'Listening…')
})

test('legacy screen states still map from the phase', () => {
  assert.equal(phaseToScreenState('listening'), 'recording')
  assert.equal(phaseToScreenState('thinking'), 'processing')
  assert.equal(phaseToScreenState('speaking'), 'speaking')
  assert.equal(phaseToScreenState('ready'), 'idle')
  assert.equal(phaseToScreenState('reconnecting'), 'idle')
})

test('live phases are exactly the ones where a call exists', () => {
  assert.ok(LIVE_PHASES.has('ready'))
  assert.ok(LIVE_PHASES.has('reconnecting'))
  assert.equal(LIVE_PHASES.has('idle'), false)
  assert.equal(LIVE_PHASES.has('error'), false)
})
