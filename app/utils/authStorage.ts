/**
 * Per-user localStorage keys and the legacy-key boundary (design §9).
 *
 * Every cache key is namespaced by the logged-in user so user B can never
 * read or upload user A's data. The one legacy pre-auth key is claimed ONLY
 * by an explicit, confirmed migration — no other code path deletes it.
 * Pure module: no Vue, no Nuxt aliases, so node:test can exercise it directly.
 */
import type { SavedCorrection } from '../composables/useSavedCorrections.ts'
import { normalizeSavedCorrections, normalizeSavedCorrection } from './savedCorrectionsStorage.ts'
import { DEFAULT_ACCENT, DEFAULT_CHARACTER, DEFAULT_LANGUAGE, DEFAULT_VOICE, normalizeLegacyCharacter } from './tutorCatalog.ts'

export interface KeyValueStore {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
  removeItem(key: string): void
}

export interface PendingEntry {
  item: SavedCorrection
  retryable: boolean
}

export interface UserPreferences {
  target_language?: string
  level?: string
  accent?: string
  voice?: string
  character?: string
  persona?: string
  style_suggestions?: boolean
  [key: string]: unknown
}

export const LEGACY_KEY = 'ziflo.savedCorrections'
// Earlier builds wrote pre-auth data here. Claiming it too means a rename
// never strands real learner corrections on disk.
export const PREAUTH_KEY = 'ziflo:saved-corrections:v1'
export const CORRECTIONS_BASE = 'ziflo.savedCorrections'
export const PENDING_BASE = 'ziflo.correctionsPending'
export const DISMISS_BASE = 'ziflo.correctionsImportDismissed'
export const PREFERENCES_BASE = 'ziflo.preferences'

export function resolveStore(store?: KeyValueStore | null): KeyValueStore | null {
  if (store) return store
  if (typeof window !== 'undefined' && window.localStorage) return window.localStorage
  const g = globalThis as { localStorage?: KeyValueStore }
  return g.localStorage ?? null
}

/** The suffix of every namespaced key: `<base>.<userID>`. */
export function userKey(base: string, userID: string): string {
  return `${base}.${userID}`
}

/**
 * Stable per-account identifier for localStorage namespacing.
 *
 * `/auth/me` returns `user.id` (the account's immutable UUID); it MUST win so
 * that changing the email can neither orphan the cache nor cross-wire one
 * account's corrections into another's. `email` is kept ONLY as the final
 * fallback for data already stored under an email key by earlier builds —
 * every new key is written under the id once present. The `user_id`/`userID`
 * aliases are tolerated for compatibility with other identity payloads.
 */
export function userIDFromAuth(user: unknown): string {
  if (!user || typeof user !== 'object') return ''
  const u = user as Record<string, unknown>
  for (const key of ['id', 'user_id', 'userID', 'email']) {
    const value = u[key]
    if (typeof value === 'string' && value) return value
  }
  return ''
}

/** null = key absent; [] = present but empty. Both are "nothing to claim". */
export function readLegacy(store?: KeyValueStore | null): SavedCorrection[] | null {
  const s = resolveStore(store)
  if (!s) return null
  for (const key of [LEGACY_KEY, PREAUTH_KEY]) {
    const raw = s.getItem(key)
    if (raw != null && raw !== '') {
      try {
        return normalizeSavedCorrections(JSON.parse(raw))
      } catch {
        return []
      }
    }
  }
  return null
}

/** Only ever called after a confirmed bulk PUT returned 2xx. */
export function clearLegacy(store?: KeyValueStore | null): void {
  const s = resolveStore(store)
  if (!s) return
  s.removeItem(LEGACY_KEY)
  s.removeItem(PREAUTH_KEY)
}

function parseList(raw: string | null): SavedCorrection[] {
  if (!raw) return []
  try {
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const out: SavedCorrection[] = []
    for (const entry of parsed) {
      const item = normalizeSavedCorrection(entry)
      if (item) out.push(item)
    }
    return out
  } catch {
    return []
  }
}

export function readUserCorrections(userID: string, store?: KeyValueStore | null): SavedCorrection[] {
  if (!userID) return []
  const s = resolveStore(store)
  return s ? parseList(s.getItem(userKey(CORRECTIONS_BASE, userID))) : []
}

export function writeUserCorrections(userID: string, items: SavedCorrection[], store?: KeyValueStore | null): void {
  if (!userID) return
  const s = resolveStore(store)
  if (s) s.setItem(userKey(CORRECTIONS_BASE, userID), JSON.stringify(items))
}

export function readPending(userID: string, store?: KeyValueStore | null): PendingEntry[] {
  if (!userID) return []
  const s = resolveStore(store)
  if (!s) return []
  const raw = s.getItem(userKey(PENDING_BASE, userID))
  if (!raw) return []
  try {
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const out: PendingEntry[] = []
    for (const entry of parsed) {
      if (!entry || typeof entry !== 'object') continue
      const item = normalizeSavedCorrection(entry.item)
      if (!item) continue
      // normalizeSavedCorrection drops UI-only flags; keep the limit badge so
      // a non-retryable item is still recognisable after a reload.
      if (entry.item && entry.item.limitExceeded === true) item.limitExceeded = true
      out.push({ item, retryable: entry.retryable !== false })
    }
    return out
  } catch {
    return []
  }
}

export function writePending(userID: string, entries: PendingEntry[], store?: KeyValueStore | null): void {
  if (!userID) return
  const s = resolveStore(store)
  if (s) s.setItem(userKey(PENDING_BASE, userID), JSON.stringify(entries))
}

export function hasDismissedImport(userID: string, store?: KeyValueStore | null): boolean {
  if (!userID) return false
  const s = resolveStore(store)
  return !!s && s.getItem(userKey(DISMISS_BASE, userID)) === '1'
}

export function setDismissedImport(userID: string, store?: KeyValueStore | null): void {
  if (!userID) return
  const s = resolveStore(store)
  if (s) s.setItem(userKey(DISMISS_BASE, userID), '1')
}

export function clearDismissedImport(userID: string, store?: KeyValueStore | null): void {
  if (!userID) return
  const s = resolveStore(store)
  if (s) s.removeItem(userKey(DISMISS_BASE, userID))
}

export function readPreferences(userID: string, store?: KeyValueStore | null): UserPreferences {
  if (!userID) return {}
  const s = resolveStore(store)
  if (!s) return {}
  try {
    const parsed = JSON.parse(s.getItem(userKey(PREFERENCES_BASE, userID)) ?? '{}')
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as UserPreferences) : {}
  } catch {
    return {}
  }
}

export function writePreferences(userID: string, prefs: UserPreferences, store?: KeyValueStore | null): void {
  if (!userID) return
  const s = resolveStore(store)
  if (s) s.setItem(userKey(PREFERENCES_BASE, userID), JSON.stringify(prefs))
}

const STRING_KEYS = ['target_language', 'level', 'accent', 'voice', 'character'] as const

/**
 * Server-wins resolution: a defined /auth/me value overrides the local cache;
 * the local value is the fallback while the server has no value yet. Always
 * returns the five allowlisted fields so callers send a full object.
 */
export function resolvePreferences(
  local: UserPreferences | null,
  server: UserPreferences | null
): UserPreferences {
  const out: UserPreferences = {}
  for (const key of STRING_KEYS) {
    const sv = server?.[key]
    const lv = local?.[key]
    if (typeof sv === 'string' && sv !== '') out[key] = sv
    else if (typeof lv === 'string' && lv !== '') out[key] = lv
  }
  const ss = server?.style_suggestions
  const ls = local?.style_suggestions
  out.style_suggestions = typeof ss === 'boolean' ? ss : typeof ls === 'boolean' ? ls : false
  return out
}

/**
 * All five SettingsPopover model values for a user, fully reinitialized on
 * every user switch. An account whose /auth/me prefs are empty (and has no
 * local cache) must get the defaults — never the previous user's strings,
 * which would otherwise be PUT into the new account on the next edit.
 */
export function hydratedPreferenceValues(
  userID: string,
  server: UserPreferences | null,
  store?: KeyValueStore | null
): {
  targetLanguage: string
  userLevel: string
  accent: string
  voice: string
  character: string
  styleSuggestions: boolean
} {
  const prefs = resolvePreferences(readPreferences(userID, store), server)
  const rawVoice = prefs.voice || DEFAULT_VOICE
  const rawChar = prefs.character || (typeof prefs.persona === 'string' ? prefs.persona : '')
  const migrated = normalizeLegacyCharacter(rawChar, rawVoice)
  return {
    targetLanguage: prefs.target_language || DEFAULT_LANGUAGE,
    userLevel: prefs.level || 'Intermediate',
    accent: prefs.accent || migrated.accent || DEFAULT_ACCENT,
    voice: rawVoice,
    character: migrated.character || DEFAULT_CHARACTER,
    styleSuggestions: prefs.style_suggestions === true,
  }
}

/** Full preferences object from the FE model values, for PUT /me/preferences. */
export function fullPreferences(values: {
  targetLanguage: string
  userLevel: string
  accent: string
  voice: string
  character: string
  styleSuggestions: boolean
}): UserPreferences {
  return {
    target_language: values.targetLanguage,
    level: values.userLevel,
    accent: values.accent,
    voice: values.voice,
    character: values.character,
    style_suggestions: values.styleSuggestions,
  }
}
