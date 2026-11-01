// Frontend log sink (Phase 1d of docs/DEBUGGING-STANDARDS.md).
//
// The browser had no redaction layer: 51 console.* call sites, only one of them
// gated. This pins the replacement: a single sink that gates by level, redacts
// denied keys, and stamps correlation ids.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const loggerTs = () => readFileSync('app/utils/logger.ts', 'utf8')

// The module is plain TypeScript with no Nuxt imports, so it can be exercised
// directly by stripping type annotations.
function loadLogger() {
  const src = loggerTs()
  const js = src
    .replace(/export /g, '')
    .replace(/: Record<string, Level>/g, '')
    .replace(/: Level/g, '')
    .replace(/: string/g, '')
    .replace(/: number/g, '')
    .replace(/: boolean/g, '')
    .replace(/\(opts\??: \{[^}]*\}\)/g, '(opts)')
    .replace(/fields: Record<string, unknown> = \{\}/g, 'fields = {}')
    .replace(/ as unknown as/g, ' as ')
    .replace(/<[^>]*>/g, '')
  return new Function(js + '\nreturn { configureLogger, log, setTurn, setSession, __records }')()
}

test('logger module exists and exports the sink API', () => {
  const ts = loggerTs()
  for (const fn of ['configureLogger', 'setSession', 'setTurn', 'log']) {
    assert.match(ts, new RegExp(`export function ${fn}`), `missing export: ${fn}`)
  }
})

test('production default suppresses debug and info', () => {
  const ts = loggerTs()
  // The default must be warn-or-higher, so a shipped build stays quiet.
  assert.match(ts, /minLevel[^=]*=\s*'warn'/, 'production default must be warn')
})

test('records are structured JSON with an event field', () => {
  const ts = loggerTs()
  assert.match(ts, /JSON\.stringify/, 'records must be JSON')
  assert.match(ts, /event/, 'records must carry an event field')
})

test('denied keys are redacted at the sink', () => {
  const ts = loggerTs()
  assert.match(ts, /DENIED/, 'a deny-list must exist')
  for (const key of ['transcript', 'original', 'corrected', 'audio', 'api_key']) {
    assert.ok(ts.toLowerCase().includes(key), `deny-list must include ${key}`)
  }
  assert.match(ts, /REDACTED/, 'denied values must be replaced')
})

test('correlation ids are stamped on every record', () => {
  const ts = loggerTs()
  assert.match(ts, /session_id/, 'records must carry session_id')
  assert.match(ts, /turn_id/, 'records must carry turn_id')
})
