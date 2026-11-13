// Reconnect policy for the browser <-> backend WebSocket.
//
// The backend resumes the provider side, but the browser socket is the one that
// actually drops (proxy idle timeout, sleep, network blip). Without a bounded
// retry the learner is stranded on an error screen even though the failure is
// transient.
import test from 'node:test'
import assert from 'node:assert/strict'

import {
  MAX_RECONNECT_ATTEMPTS,
  reconnectDelayMs,
  shouldAttemptReconnect,
} from '../app/utils/wsReconnect.ts'

test('reconnect delay grows exponentially and caps', () => {
  assert.equal(reconnectDelayMs(1), 500)
  assert.equal(reconnectDelayMs(2), 1000)
  assert.equal(reconnectDelayMs(3), 2000)
  assert.equal(reconnectDelayMs(4), 4000)
  assert.equal(reconnectDelayMs(5), 8000)
  assert.equal(reconnectDelayMs(9), 8000)
})

test('reconnect delay is zero for a non-attempt', () => {
  assert.equal(reconnectDelayMs(0), 0)
  assert.equal(reconnectDelayMs(-3), 0)
})

test('reconnect only when the drop was unexpected and attempts remain', () => {
  assert.equal(shouldAttemptReconnect({ userEnded: false, wasActive: true, attempt: 0 }), true)
  assert.equal(shouldAttemptReconnect({ userEnded: false, wasActive: true, attempt: MAX_RECONNECT_ATTEMPTS - 1 }), true)
  assert.equal(shouldAttemptReconnect({ userEnded: false, wasActive: true, attempt: MAX_RECONNECT_ATTEMPTS }), false)
  assert.equal(shouldAttemptReconnect({ userEnded: true, wasActive: true, attempt: 0 }), false)
  assert.equal(shouldAttemptReconnect({ userEnded: false, wasActive: false, attempt: 0 }), false)
})
