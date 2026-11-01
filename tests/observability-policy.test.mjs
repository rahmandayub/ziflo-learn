// Observability policy checks (Phase 0 of docs/DEBUGGING-STANDARDS.md).
//
// These are source scans, not behavior tests. They exist because the existing
// debug-logging test only inspects s.debugf(...), which let ten payload leaks
// ship (see §2.1 of the standards). A scan is the right tool for a *policy*
// invariant: it fails for code that has not been written yet.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'

const ROOT = process.cwd()

// ------------------------------------------------------------------ fixtures

function walk(dir, exts) {
  const out = []
  for (const entry of readdirSync(dir)) {
    if (entry === 'node_modules' || entry === '.git' || entry === '.nuxt' || entry === '.output') continue
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) out.push(...walk(full, exts))
    else if (exts.some((e) => full.endsWith(e))) out.push(full)
  }
  return out
}

const goSources = () =>
  walk(join(ROOT, 'backend'), ['.go']).filter((f) => !f.endsWith('_test.go'))
const tsSources = () => walk(join(ROOT, 'app'), ['.ts', '.vue'])

const rel = (f) => relative(ROOT, f)

// --------------------------------------------------------------- call parser

/** Strip string literals and length-projections so only payload identifiers remain. */
function projectionsOnly(src) {
  return src
    .replace(/`(?:[^`\\]|\\.)*`/g, '``')
    .replace(/"(?:[^"\\]|\\.)*"/g, '""')
    .replace(/'(?:[^'\\]|\\.)*'/g, "''")
    .replace(/\blen\s*\([^()]*\)/g, 'LEN')
    .replace(/\.length\b/g, 'LEN')
    // Type guards reveal nothing about the value: `typeof msg.message === 'string'`.
    .replace(/typeof\s+[\w.$]+\s*(?:===|!==)\s*['"][^'"]*['"]/g, 'TYPEGUARD')
    .replace(/typeof\s+[\w.$]+/g, 'TYPEGUARD')
    // Boolean projections reveal nothing about the payload: `topic != ""`,
    // `x != nil`, `n == 0`. Keep the truthiness, drop the identifier.
    .replace(/\b[\w.$]+\s*(?:!=|==)\s*(?:nil|0|""|''|\[\])/g, 'BOOL')
    .replace(/\b(?:nil|0|""|''|\[\])\s*(?:!=|==)\s*[\w.$]+/g, 'BOOL')
}

/**
 * Extract every call to one of `names` with balanced parentheses, so multi-line
 * calls are captured whole. Returns { text, offset }.
 */
function extractCalls(src, names) {
  const calls = []
  for (const name of names) {
    let idx = 0
    while ((idx = src.indexOf(name + '(', idx)) !== -1) {
      // Reject method calls like foo.log.Printf( that merely contain the name.
      const before = src[idx - 1]
      if (before && /[\w.$]/.test(before)) {
        idx += name.length
        continue
      }
      let depth = 0
      let i = idx + name.length
      for (; i < src.length; i++) {
        if (src[i] === '(') depth++
        else if (src[i] === ')') {
          depth--
          if (depth === 0) break
        }
      }
      calls.push({ name, text: src.slice(idx, i + 1), offset: idx })
      idx = i + 1
    }
  }
  return calls
}

// Identifiers that must never reach a log sink. Matches Appendix C.
const DENIED = [
  'text', 'transcript', 'original', 'corrected', 'corrected_full', 'correctedfull',
  'audio', 'base64', 'payload', 'prompt', 'msg', 'message', 'data', 'topic',
  'setupebytes', 'setupbytes', 'promptbytes', 'ccbytes', 'raw',
]

// Stems catch camelCase compounds like base64Str, audioBytes, transcriptText.
const DENIED_STEMS = ['base64', 'transcript', 'payload', 'apikey', 'audiobytes', 'pcm']

function deniedTokens(callText) {
  const clean = projectionsOnly(callText)
  const hits = []
  for (const tok of clean.match(/[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*/g) || []) {
    // Only the terminal segment is the value being logged. `msg.data` is the
    // audio payload (denied); `data.Status` is a safe enum (allowed).
    const last = tok.split('.').pop().toLowerCase()
    if (DENIED.includes(last) || DENIED_STEMS.some((s) => last.startsWith(s))) hits.push(tok)
  }
  return [...new Set(hits)]
}

// -------------------------------------------------------------------- checks

test('backend log calls never pass payloads (log.Printf/Println/Fatalf/debugf)', () => {
  const offenders = []
  for (const file of goSources()) {
    const src = readFileSync(file, 'utf8')
    // Include the injected-sink helpers: a payload passed there is just as
    // leaked as one passed to log.Printf.
    const sinks = [
      'log.Printf', 'log.Println', 'log.Print', 'log.Fatalf', 's.debugf',
      'c.logDebug', 'c.logInfo', 'c.logWarn', 'c.logError',
      's.log.Debug', 's.log.Info', 's.log.Warn', 's.log.Error',
    ]
    for (const call of extractCalls(src, sinks)) {
      const safe = src.slice(Math.max(0, call.offset - 200), call.offset).includes('log-safe:')
      if (safe) continue
      const hits = deniedTokens(call.text)
      if (hits.length) offenders.push(`${rel(file)}: ${hits.join(', ')} in ${call.text.split('\n')[0].trim()}`)
    }
  }
  assert.deepEqual(offenders, [], 'payload identifiers must not be logged:\n' + offenders.join('\n'))
})

test('frontend console calls never pass payloads', () => {
  const offenders = []
  for (const file of tsSources()) {
    const src = readFileSync(file, 'utf8')
    // Include the shared sink: a payload passed to debug()/warn() is leaked
    // just as surely as one passed to console.log.
    const sinks = [
      'console.log', 'console.warn', 'console.error', 'console.info', 'console.debug',
      'debug', 'info', 'warn', 'error', 'log',
    ]
    for (const call of extractCalls(src, sinks)) {
      const safe = src.slice(Math.max(0, call.offset - 200), call.offset).includes('log-safe:')
      if (safe) continue
      const hits = deniedTokens(call.text)
      if (hits.length) offenders.push(`${rel(file)}: ${hits.join(', ')} in ${call.text.split('\n')[0].trim()}`)
    }
  }
  assert.deepEqual(offenders, [], 'payload identifiers must not reach the browser console:\n' + offenders.join('\n'))
})

test('log.Fatalf is never called from a goroutine', () => {
  const offenders = []
  for (const file of goSources()) {
    const lines = readFileSync(file, 'utf8').split('\n')
    let inGoroutine = false
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i]
      if (/^\s*go func\(/.test(line) || /^\s*go func\s*\(/.test(line)) inGoroutine = true
      // A goroutine literal closes with "}()" at the same or deeper indentation.
      if (inGoroutine && /^\s*\}\(\)/.test(line)) inGoroutine = false
      if (inGoroutine && line.includes('log.Fatalf')) {
        offenders.push(`${rel(file)}:${i + 1}`)
      }
    }
  }
  assert.deepEqual(offenders, [], 'log.Fatalf inside a goroutine skips graceful shutdown:\n' + offenders.join('\n'))
})

test('provider error text is never forwarded to the browser', () => {
  const offenders = []
  for (const file of goSources()) {
    const src = readFileSync(file, 'utf8')
    // Direct assignment, and the concatenation/format forms that slip past it.
    for (const pattern of [
      /Message:\s*\w+(?:\.\w+)*\.Error\(\)/,
      /Message:\s*[^,\n]*\+\s*\w+(?:\.\w+)*\.Error\(\)/,
      /Message:\s*fmt\.Sprintf\([^)]*\w+\.Error\(\)/,
    ]) {
      const m = src.match(pattern)
      if (m) offenders.push(`${rel(file)}: ${m[0].trim()}`)
    }
  }
  assert.deepEqual(offenders, [], 'raw error strings must not cross the wire:\n' + offenders.join('\n'))
})
