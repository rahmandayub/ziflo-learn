// Preferences hydration: /auth/me is authoritative (server wins), the local
// per-user key is only a cache, and the PUT sends the FULL object.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  PREFERENCES_BASE,
  userKey,
  resolvePreferences,
  writePreferences,
  readPreferences,
  fullPreferences,
  hydratedPreferenceValues,
} from '../app/utils/authStorage.ts'

class MemoryStore {
  constructor(seed = {}) {
    this.map = new Map(Object.entries(seed))
  }
  getItem(k) {
    return this.map.has(k) ? this.map.get(k) : null
  }
  setItem(k, v) {
    this.map.set(k, String(v))
  }
  removeItem(k) {
    this.map.delete(k)
  }
}

test('preferences from /auth/me win over local values', () => {
  const local = { target_language: 'Indonesian', level: 'Beginner', voice: 'Kore', style_suggestions: true }
  const server = { target_language: 'English', level: 'Advanced', accent: 'en-US', voice: 'Aoede', character: 'Maya', style_suggestions: false }
  const merged = resolvePreferences(local, server)

  assert.equal(merged.target_language, 'English', 'target_language must come from /auth/me')
  assert.equal(merged.level, 'Advanced', 'level must come from /auth/me')
  assert.equal(merged.accent, 'en-US', 'accent must come from /auth/me')
  assert.equal(merged.voice, 'Aoede', 'voice must come from /auth/me')
  assert.equal(merged.character, 'Maya', 'character must come from /auth/me')
  assert.equal(merged.style_suggestions, false, 'boolean false from server must win, not be dropped')
})

test('the full preferences object is sent on PUT', () => {
  const full = fullPreferences({
    targetLanguage: 'English',
    userLevel: 'Intermediate',
    accent: 'en-US',
    voice: 'Fenrir',
    character: 'Marcus',
    styleSuggestions: true,
  })
  assert.deepEqual(full, {
    target_language: 'English',
    level: 'Intermediate',
    accent: 'en-US',
    voice: 'Fenrir',
    character: 'Marcus',
    style_suggestions: true,
  })
  assert.equal(Object.keys(full).length, 6, 'all six allowlisted fields, never a partial patch')
})

test('preferences cache is namespaced and survives as a fallback', () => {
  const store = new MemoryStore()
  writePreferences('u1', { level: 'Beginner' }, store)
  assert.ok(store.getItem(userKey(PREFERENCES_BASE, 'u1')))
  assert.deepEqual(readPreferences('u2', store), {}, 'another user has no cache')

  // With no server values yet, the local cache still supplies usable defaults.
  const merged = resolvePreferences(readPreferences('u1', store), null)
  assert.equal(merged.level, 'Beginner', 'local path stays functional before /auth/me has values')
  assert.equal(merged.style_suggestions, false)
})

test('switching users with empty server preferences resets all fields so no old value is carried into the new PUT', () => {
  const store = new MemoryStore()
  const userAPrefs = {
    target_language: 'Indonesian',
    level: 'Beginner',
    accent: 'en-GB',
    voice: 'Kore',
    character: 'Claire',
    style_suggestions: true,
  }
  const a = hydratedPreferenceValues('user-a', userAPrefs, store)
  assert.deepEqual(a, {
    targetLanguage: 'Indonesian',
    userLevel: 'Beginner',
    accent: 'en-GB',
    voice: 'Kore',
    character: 'Claire',
    styleSuggestions: true,
  })

  // User B: /auth/me returns empty preferences and B has no local cache.
  const b = hydratedPreferenceValues('user-b', {}, store)
  assert.deepEqual(b, {
    targetLanguage: 'English',
    userLevel: 'Intermediate',
    accent: 'en-US',
    voice: 'Aoede',
    character: 'Maya',
    styleSuggestions: false,
  }, 'every field must be reinitialized to its default, never left as user A value')

  const putForB = fullPreferences(b)
  assert.deepEqual(putForB, {
    target_language: 'English',
    level: 'Intermediate',
    accent: 'en-US',
    voice: 'Aoede',
    character: 'Maya',
    style_suggestions: false,
  })
  assert.equal(
    Object.values(putForB).some((v) =>
      ['Indonesian', 'Beginner', 'Kore', 'Claire', 'en-GB'].includes(v)
    ),
    false,
    'the new account PUT must not contain any of the previous user values'
  )

  // The component must drive its refs from this full reinitialization.
  const source = readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')
  assert.match(
    source,
    /hydratedPreferenceValues\(uid, auth\.preferences\.value\)/,
    'SettingsPopover must fully reinitialize all five refs on account switch'
  )
})
