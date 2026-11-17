// Per-user localStorage keys and the legacy-key boundary (design §9).
// The state table in §9 is the whole rule for legacy corrections: no other
// path may delete a legacy key. These are pure node:test tests: the storage
// is injected, so no window / DOM is needed.
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  LEGACY_KEY,
  PREAUTH_KEY,
  CORRECTIONS_BASE,
  PENDING_BASE,
  DISMISS_BASE,
  PREFERENCES_BASE,
  userKey,
  userIDFromAuth,
  readLegacy,
  clearLegacy,
  readUserCorrections,
  writeUserCorrections,
  hasDismissedImport,
  setDismissedImport,
  clearDismissedImport,
  readPreferences,
  writePreferences,
  resolvePreferences,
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
  snapshot() {
    return Object.fromEntries(this.map)
  }
}

const item = (id) => ({ id, original: `orig-${id}`, corrected: `corr-${id}`, explanation: '', savedAt: 1 })

test('userKey namespaces every per-user key', () => {
  assert.equal(userKey(CORRECTIONS_BASE, 'u1'), 'ziflo.savedCorrections.u1')
  assert.equal(userKey(PENDING_BASE, 'u1'), 'ziflo.correctionsPending.u1')
  assert.equal(userKey(DISMISS_BASE, 'u1'), 'ziflo.correctionsImportDismissed.u1')
  assert.equal(userKey(PREFERENCES_BASE, 'u1'), 'ziflo.preferences.u1')
  assert.notEqual(userKey(CORRECTIONS_BASE, 'u1'), userKey(CORRECTIONS_BASE, 'u2'))
})

test('namespacing prefers the stable id over email when both are present', () => {
  const user = {
    id: '3f2504e0-4f89-41d3-9a0c-0305e82c3301',
    email: 'learner@example.com',
    name: 'Learner',
  }
  const key = userIDFromAuth(user)
  assert.equal(key, user.id, 'the immutable UUID must win, so an email change cannot cross-wire caches')
  assert.equal(userKey(CORRECTIONS_BASE, key), `ziflo.savedCorrections.${user.id}`)

  // Email is only a fallback for caches written by earlier builds.
  assert.equal(userIDFromAuth({ email: 'old@example.com' }), 'old@example.com')
})

test('readLegacy returns null when absent and items when present', () => {
  const store = new MemoryStore()
  assert.equal(readLegacy(store), null, 'absent legacy key must be distinguishable from an empty list')

  store.setItem(LEGACY_KEY, JSON.stringify([item('a'), item('b')]))
  assert.deepEqual(readLegacy(store).map((i) => i.id), ['a', 'b'])

  // The pre-auth key written by earlier builds is also claimable, so real
  // learner data is never stranded by a rename.
  const old = new MemoryStore({ [PREAUTH_KEY]: JSON.stringify([item('old')]) })
  assert.deepEqual(readLegacy(old).map((i) => i.id), ['old'])
})

test('clearLegacy removes only legacy keys, never per-user keys', () => {
  const userK = userKey(CORRECTIONS_BASE, 'u1')
  const store = new MemoryStore({
    [LEGACY_KEY]: JSON.stringify([item('a')]),
    [PREAUTH_KEY]: JSON.stringify([item('old')]),
    [userK]: JSON.stringify([item('u1')]),
  })
  clearLegacy(store)
  assert.equal(store.getItem(LEGACY_KEY), null)
  assert.equal(store.getItem(PREAUTH_KEY), null)
  assert.ok(store.getItem(userK), 'per-user cache must survive a legacy clear')
})

test('the import dismiss flag is per-user', () => {
  const store = new MemoryStore()
  assert.equal(hasDismissedImport('u1', store), false)
  setDismissedImport('u1', store)
  assert.equal(hasDismissedImport('u1', store), true)
  assert.equal(hasDismissedImport('u2', store), false, 'one user dismissing must not silence another')
  clearDismissedImport('u1', store)
  assert.equal(hasDismissedImport('u1', store), false)
})

test('per-user corrections cache round-trips through the namespaced key', () => {
  const store = new MemoryStore()
  assert.deepEqual(readUserCorrections('u1', store), [])
  writeUserCorrections('u1', [item('a'), item('b')], store)
  assert.deepEqual(readUserCorrections('u1', store).map((i) => i.id), ['a', 'b'])
  assert.deepEqual(readUserCorrections('u2', store), [], 'user B cannot read user A cache')
})

test('preferences are cached per user and resolved server-wins', () => {
  const store = new MemoryStore()
  writePreferences('u1', { level: 'Beginner', voice: 'Kore' }, store)
  assert.equal(readPreferences('u2', store).level, undefined)
  const merged = resolvePreferences(readPreferences('u1', store), {
    target_language: 'English',
    level: 'Intermediate',
  })
  assert.equal(merged.level, 'Intermediate', '/auth/me value must win over local cache')
  assert.equal(merged.voice, 'Kore', 'local value kept when server has no value')
  assert.equal(Object.prototype.hasOwnProperty.call(merged, 'style_suggestions'), true, 'full object')
})
