// Frontend correlation + error-code contract (Phase 1a of docs/DEBUGGING-STANDARDS.md).
//
// The browser must (a) learn the session id from the server so its logs can be
// joined to backend logs, and (b) branch on the stable `code` field rather than
// surfacing provider prose.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const sessionTs = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')

test('client stores the session id from the status frame', () => {
  const ts = sessionTs()
  assert.match(ts, /sessionId/, 'client must track a session id')
  assert.match(
    ts,
    /msg\.session_id/,
    'must read session_id off the wire'
  )
})

test('session id is stamped on the shared sink, not per call site', () => {
  const ts = sessionTs()
  // The id is set once on the sink, so every record carries it.
  assert.match(ts, /setSession\(sessionId\)/, 'must configure the sink with the session id')
  const logger = readFileSync('app/utils/logger.ts', 'utf8')
  assert.match(logger, /session_id: sessionId/, 'the sink must stamp session_id on each record')
})

test('server error branch uses the stable code, not raw provider prose', () => {
  const ts = sessionTs()
  assert.match(ts, /msg\.code/, 'client must read the error code')
  // The user-facing message must come from a code->message map, so a provider
  // change cannot alter what the learner reads.
  assert.match(
    ts,
    /ERROR_MESSAGES|errorMessageFor|codeMessage/,
    'error text must be derived from a stable code map'
  )
})

test('known error codes are mapped to user-safe copy', () => {
  const ts = sessionTs()
  for (const code of [
    'upstream_unavailable',
    'upstream_error',
    'upstream_rate_limited',
    'session_lost',
    'reconnect_exhausted',
    'config_missing_key',
    'session_max_lifetime',
  ]) {
    assert.ok(ts.includes(code), `error code ${code} must be handled`)
  }
})

test('a rate-limited tutor is a notice, never a fatal error screen', () => {
  const ts = sessionTs()
  // The error branch must special-case the rate-limit code before the fatal
  // path: the call stays up and the learner keeps talking.
  assert.match(
    ts,
    /upstream_rate_limited[\s\S]{0,400}showNotice/,
    'rate limits must surface as a transient notice'
  )
  assert.match(
    ts,
    /errorMessageFor\(msg\.code, msg\.message\)/,
    'the notice copy must still come from the stable code map'
  )
})
