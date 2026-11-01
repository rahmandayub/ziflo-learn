// Manual-VAD debug diagnostics must exist behind an opt-in flag and must never
// log audio content, transcript text, or other PII.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const sessionTs = () => readFileSync('app/composables/useLiveSession.ts', 'utf8')
const nuxtConfig = () => readFileSync('nuxt.config.ts', 'utf8')
const configGo = () => readFileSync('backend/internal/config/config.go', 'utf8')
const sessionGo = () => readFileSync('backend/internal/session/session.go', 'utf8')
const envExample = () => readFileSync('backend/.env.example', 'utf8')

// ------------------------------------------------------------- opt-in flags

test('backend debug flag is opt-in and off by default', () => {
  const cfg = configGo()
  assert.match(cfg, /ZIFLO_DEBUG/, 'must read ZIFLO_DEBUG')
  assert.match(
    cfg,
    /case "1", "true", "yes", "on":\s*return true[\s\S]*?default:\s*return false/,
    'only explicit truthy values enable debug'
  )
  assert.match(cfg, /Debug:\s+isDebugEnabled\(\)/, 'config must carry the resolved flag')
})

test('frontend debug flag is opt-in and baked into public runtime config', () => {
  const nuxt = nuxtConfig()
  assert.match(nuxt, /NUXT_PUBLIC_DEBUG/, 'must read NUXT_PUBLIC_DEBUG')
  assert.match(nuxt, /debug: isTruthyEnv\(process\.env\.NUXT_PUBLIC_DEBUG\)/, 'must map to public.debug')
  assert.match(
    nuxt,
    /v === '1' \|\| v === 'true' \|\| v === 'yes' \|\| v === 'on'/,
    'only explicit truthy values enable debug'
  )
})

test('debug flag is documented in .env.example', () => {
  assert.match(envExample(), /ZIFLO_DEBUG=/, 'operator must discover the flag')
})

// ------------------------------------------------------- backend event logs

test('backend logs activityStart, activityEnd and turn_cancel with turn id', () => {
  const go = sessionGo()

  assert.match(go, /debugf\("activityStart turn=%d t=%s"/, 'activityStart log with turn id + time')
  assert.match(go, /debugf\("activityEnd turn=%d t=%s \(held %dms\)"/, 'activityEnd log with turn id + held')
  assert.match(go, /debugf\("turn_cancel turn=%d t=%s \(held %dms\)/, 'turn_cancel log with turn id')
})

test('backend logs suppressed replies with reason and age', () => {
  const go = sessionGo()
  assert.match(go, /func \(s \*Session\) logSuppressedReply\(kind string\)/, 'dedicated suppressor log')
  assert.match(
    go,
    /debugf\("suppressed %s turn=%d age=%dms reason=%q"/,
    'suppression log must include kind, turn, age and reason'
  )
  // All four suppressed event kinds must report.
  for (const kind of ['audio', 'transcript/', 'turn_complete', 'learning_feedback']) {
    assert.ok(go.includes(`logSuppressedReply("${kind}`), `must log suppression of ${kind}`)
  }
})

test('backend logs input transcription delta after activityEnd', () => {
  const go = sessionGo()
  assert.match(go, /func \(s \*Session\) logInputTranscriptionDelta/, 'delta helper must exist')
  assert.match(
    go,
    /debugf\("input transcript \+%dms after activityEnd \(turn=%d, chars=%d\)"/,
    'delta log must report ms, turn and length'
  )
  assert.match(go, /logInputTranscriptionDelta\(speaker, text\)/, 'must be wired into OnTranscription')
})

test('backend debug logging is gated on the flag everywhere', () => {
  const go = sessionGo()
  assert.match(go, /func \(s \*Session\) debugEnabled\(\) bool \{\s*return s\.cfg != nil && s\.cfg\.Debug/, 'flag gate')
  // debugf must return early when the flag is off, whichever sink it uses.
  assert.match(
    go,
    /func \(s \*Session\) debugf\(format string, args \.\.\.interface\{\}\) \{\s*if !s\.debugEnabled\(\) \{\s*return\s*\}/,
    'debugf is gated'
  )
  // It must go through the injected sink (so redaction applies), not the
  // global logger, when one is present.
  assert.match(go, /s\.log\.Debug\("session\.debug"/, 'debugf uses the injected sink')
})

// ------------------------------------------------------ frontend event logs

test('frontend logs the same manual-VAD events behind the flag', () => {
  const ts = sessionTs()

  assert.match(ts, /debugLog\('activityStart'/, 'activityStart event')
  assert.match(ts, /debugLog\('activityEnd'/, 'activityEnd event')
  assert.match(ts, /debugLog\('turn_cancel'/, 'turn_cancel event')
  assert.match(ts, /debugLog\('input\.transcript'/, 'input transcript delta event')
  assert.match(ts, /debugLog\('interrupted'/, 'interrupted event')
  assert.match(ts, /debugLog\('reply\.turn_complete'/, 'reply completion event')
  assert.match(ts, /debugLog\('activityStart\.ignored'/, 'ignored duplicate start event')
})

test('frontend debug output is gated and prefixed', () => {
  const ts = sessionTs()
  assert.match(
    ts,
    /const debugLog = \(event: string, detail: string\) => \{\s*if \(!debugEnabled\(\)\) return\s*console\.log\(`\[LIVE\]\[debug\] session=\$\{sessionId \|\| '-'?\} turn=\$\{turnSeq\} \$\{event\} \$\{detail\}`\)/,
    'debugLog must no-op when disabled and tag lines with session and turn id'
  )
  assert.match(ts, /debugFlag = Boolean\(\(cfg\.public as Record<string, unknown>\)\.debug\)/, 'reads public.debug')
})

// ------------------------------------------------------------------ no PII

test('debug logs never include transcript text or audio payloads', () => {
  const ts = sessionTs()
  const go = sessionGo()

  // The transcript debug line reports length, never content.
  assert.match(ts, /chars=\$\{String\(msg\.message\)\.length\}/, 'frontend logs transcript length only')
  // Any use of the transcript payload in a debug line must be reduced to its
  // length; a bare msg.message (or msg.message passed whole) is a PII leak.
  const debugLines = [...ts.matchAll(/debugLog\([^\n]*/g)].map((m) => m[0])
  for (const line of debugLines) {
    if (line.includes('msg.message')) {
      assert.match(line, /String\(msg\.message\)\.length/, `debug line leaks transcript text: ${line}`)
    }
  }
  assert.doesNotMatch(ts, /debugLog\([^\n]*\$\{msg\.message\}/, 'frontend must not interpolate transcript text')

  assert.match(go, /chars=%d[^\n]*len\(text\)/, 'backend logs transcript length only')
  // Every debugf call that touches a transcript/audio payload must pass only
  // its length, never the value itself.
  const debugfCalls = [...go.matchAll(/s\.debugf\([\s\S]*?\)\n/g)].map((m) => m[0])
  for (const call of debugfCalls) {
    // Allow the length-only form len(text); anything else that passes the
    // payload itself (bare text, text[:n], data, base64) is a leak.
    const withoutLength = call.replace(/len\(\s*(text|data|base64)\s*\)/g, 'LEN')
    assert.doesNotMatch(
      withoutLength,
      /\b(text|data|base64)\b/,
      `debugf leaks payload: ${call.trim()}`
    )
  }
})

// --------------------------------------------------- behavior is unchanged

test('debug instrumentation does not alter the activity signals', () => {
  const ts = sessionTs()

  // The wire frames are untouched by the logging additions.
  assert.match(ts, /ws\.send\(JSON\.stringify\(\{ type: 'turn_start', turn_id: turnSeq \}\)\)/, 'turn_start unchanged')
  assert.match(ts, /ws\.send\(JSON\.stringify\(\{ type: 'turn_complete', turn_id: turnSeq \}\)\)/, 'turn_complete unchanged')
  assert.match(ts, /ws\.send\(JSON\.stringify\(\{ type: 'turn_cancel', turn_id: turnSeq \}\)\)/, 'turn_cancel unchanged')
})
