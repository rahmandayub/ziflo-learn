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
  WS_CLOSE_GOING_AWAY,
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

test('does not reconnect on 1001 going away or server_draining, but retries 1006', () => {
  assert.equal(WS_CLOSE_GOING_AWAY, 1001)
  assert.equal(
    shouldAttemptReconnect({ userEnded: false, wasActive: true, attempt: 0, closeCode: 1001 }),
    false,
  )
  assert.equal(
    shouldAttemptReconnect({ userEnded: false, wasActive: true, attempt: 0, serverDraining: true }),
    false,
  )
  assert.equal(
    shouldAttemptReconnect({ userEnded: false, wasActive: true, attempt: 0, closeCode: 1006 }),
    true,
  )
})
