// Frontend log sink. One place decides level gating, redaction and
// correlation, so call sites emit semantic events instead of formatting
// strings (docs/DEBUGGING-STANDARDS.md LOG-19, DEC-3).
//
// No Nuxt imports: this module is plain TypeScript so it can be unit-tested and
// used from any composable or component.

export type Level = 'debug' | 'info' | 'warn' | 'error'

const RANK: Record<Level, number> = { debug: 10, info: 20, warn: 30, error: 40 }

// Production default: a shipped build stays quiet unless explicitly enabled.
let minLevel: Level = 'warn'
let sessionId = ''
let turnId = 0

// Denied keys mirror the backend sink (Appendix C). Anything carrying learner
// content, audio, or credentials is replaced before it can reach the console.
const DENIED = new Set([
  'text', 'transcript', 'original', 'corrected', 'corrected_full', 'rule',
  'why_wrong', 'audio', 'data', 'payload', 'base64', 'api_key', 'key',
  'authorization', 'token', 'handle', 'prompt', 'message', 'topic',
])

// Stems catch camelCase compounds such as audioBytes or base64Str.
const DENIED_STEMS = ['base64', 'transcript', 'payload', 'apikey', 'audiobytes', 'pcm']

const REDACTED = '[REDACTED]'
const MAX_STRING = 200

function isDenied(key: string): boolean {
  const k = key.toLowerCase()
  if (DENIED.has(k)) return true
  return DENIED_STEMS.some((stem) => k.startsWith(stem))
}

/** Replace denied values and bound long strings. Returns a redaction flag. */
function sanitize(fields: Record<string, unknown>): { out: Record<string, unknown>; cut: boolean } {
  const out: Record<string, unknown> = {}
  let cut = false
  for (const [k, v] of Object.entries(fields)) {
    if (isDenied(k)) {
      out[k] = REDACTED
      continue
    }
    if (typeof v === 'string' && v.length > MAX_STRING) {
      out[k] = v.slice(0, MAX_STRING)
      cut = true
      continue
    }
    out[k] = v
  }
  if (cut) out.truncated = true
  return { out, cut }
}

/** Configure the sink once at session start. */
export function configureLogger(opts: { debug?: boolean; sessionId?: string } = {}) {
  minLevel = opts.debug ? 'debug' : 'warn'
  if (opts.sessionId !== undefined) sessionId = opts.sessionId
}

/** Set the server-minted correlation id (TRC-2). */
export function setSession(id: string) {
  sessionId = id
}

/** Set the turn currently in flight (TRC-3). */
export function setTurn(id: number) {
  turnId = id
}

/** Reset per-session state so a new call cannot inherit the old ids. */
export function resetLogger() {
  sessionId = ''
  turnId = 0
}

/**
 * Emit one record. `fields` must contain projections (lengths, statuses,
 * counts) — never a raw payload. The sink redacts as a backstop, but call
 * sites must not rely on that alone.
 */
export function log(level: Level, event: string, fields: Record<string, unknown> = {}) {
  if (RANK[level] < RANK[minLevel]) return
  const { out } = sanitize(fields)
  const record = {
    ts: new Date().toISOString(),
    level,
    event,
    session_id: sessionId,
    turn_id: turnId,
    ...out,
  }
  const line = JSON.stringify(record)
  if (level === 'error') console.error(line)
  else if (level === 'warn') console.warn(line)
  else console.log(line)
}

/** Convenience wrappers so call sites read as intent, not severity. */
export const debug = (event: string, fields?: Record<string, unknown>) => log('debug', event, fields)
export const info = (event: string, fields?: Record<string, unknown>) => log('info', event, fields)
export const warn = (event: string, fields?: Record<string, unknown>) => log('warn', event, fields)
export const error = (event: string, fields?: Record<string, unknown>) => log('error', event, fields)
