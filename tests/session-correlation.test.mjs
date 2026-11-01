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

test('session id is included in the client debug log line', () => {
  const ts = sessionTs()
  // debugLog must emit the id so a console screenshot is joinable.
  const debugLog = ts.match(/const debugLog = \([\s\S]*?\n  \}/)
  assert.ok(debugLog, 'debugLog must exist')
  assert.match(debugLog[0], /session/, 'debugLog must include the session id')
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
    'session_lost',
    'reconnect_exhausted',
    'config_missing_key',
    'session_max_lifetime',
  ]) {
    assert.ok(ts.includes(code), `error code ${code} must be handled`)
  }
})
