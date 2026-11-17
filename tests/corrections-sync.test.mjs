// Corrections sync state machine (design §9 state table + pending queue).
// The anti-goal is silent data loss: legacy keys are only claimed on an
// explicit confirmed import, and pending items survive failures and logout.
import test from 'node:test'
import assert from 'node:assert/strict'
import {
  LEGACY_KEY,
  CORRECTIONS_BASE,
  PENDING_BASE,
  userKey,
  readLegacy,
  readPending,
  readUserCorrections,
  hasDismissedImport,
} from '../app/utils/authStorage.ts'
import {
  setActiveUser,
  clearSyncMemory,
  pendingForActive,
  markPending,
  toWire,
  fromWire,
  toLocalCorrections,
  pushPending,
  migrate,
} from '../app/utils/correctionsSync.ts'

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

const item = (id) => ({
  id: `sc_${id}`,
  original: `orig ${id}`,
  corrected: `corr ${id}`,
  explanation: 'why',
  savedAt: 1,
  turnId: 7,
})

function fakeApi({ migrated = false, postResults = [], bulkResult, listItems = [] } = {}) {
  const calls = { isMigrated: 0, bulk: 0, post: [], list: 0 }
  return {
    calls,
    api: {
      async isMigrated() {
        calls.isMigrated++
        return migrated
      },
      async postCorrection(wire) {
        calls.post.push(wire)
        return postResults.shift() ?? { ok: true, status: 200, item: wire }
      },
      async bulkUpsert(items) {
        calls.bulk++
        return bulkResult ?? { ok: true, status: 200, items }
      },
      async listCorrections() {
        calls.list++
        return listItems
      },
    },
  }
}

test('legacy key is claimed only when not migrated and confirmed', async () => {
  const store = new MemoryStore({ [LEGACY_KEY]: JSON.stringify([item('a')]) })
  const { api, calls } = fakeApi()
  const result = await migrate('u1', api, { import: true }, store)

  assert.equal(result.status, 'migrated')
  assert.equal(calls.bulk, 1, 'confirm performs exactly one bulk PUT')
  assert.equal(readLegacy(store), null, 'legacy key deleted only after 2xx')
  assert.deepEqual(
    readUserCorrections('u1', store).map((i) => i.original),
    ['orig a'],
    'contents moved into the per-user key'
  )
})

test('decline keeps legacy key and marker unset', async () => {
  const store = new MemoryStore({ [LEGACY_KEY]: JSON.stringify([item('a')]) })
  const { api, calls } = fakeApi({ migrated: false })
  const result = await migrate('u1', api, { import: false }, store)

  assert.equal(result.status, 'declined')
  assert.equal(calls.bulk, 0, 'decline never uploads')
  assert.deepEqual(readLegacy(store).map((i) => i.id), ['sc_a'], 'legacy key kept')
  assert.equal(hasDismissedImport('u1', store), false, 'no don\'t-ask => no dismiss flag')
})

test('decline with don\'t-ask sets the per-user dismiss flag', async () => {
  const store = new MemoryStore({ [LEGACY_KEY]: JSON.stringify([item('a')]) })
  const { api, calls } = fakeApi({ migrated: false })
  const result = await migrate('u1', api, { import: false, dontAsk: true }, store)

  assert.equal(result.status, 'declined-dismissed')
  assert.equal(calls.bulk, 0)
  assert.equal(hasDismissedImport('u1', store), true, 'per-user dismiss flag set')
  assert.equal(hasDismissedImport('u2', store), false)
  assert.deepEqual(readLegacy(store).map((i) => i.id), ['sc_a'], 'legacy key still kept')
})

test('already migrated leaves the legacy key untouched', async () => {
  const store = new MemoryStore({ [LEGACY_KEY]: JSON.stringify([item('a')]) })
  const { api, calls } = fakeApi({ migrated: true })
  const result = await migrate('u1', api, { import: true }, store)

  assert.equal(result.status, 'untouched')
  assert.equal(calls.bulk, 0, 'never upload for an already-migrated account')
  assert.equal(readLegacy(store).map((i) => i.id)[0], 'sc_a', 'never delete a legacy key here')
})

test('logout keeps pending corrections on disk', async () => {
  const store = new MemoryStore()
  setActiveUser('u1')
  markPending('u1', item('offline'), store)

  // A failed flush must not drop the item — it stays queued for next login.
  const failing = fakeApi({ postResults: [{ ok: false, status: 503 }], listItems: [] })
  await pushPending('u1', failing.api, store)
  assert.equal(readPending('u1', store).length, 1, 'failed POST keeps the pending item')

  // Logout clears in-memory session state only; disk keys survive.
  clearSyncMemory()
  assert.deepEqual(pendingForActive(store), [], 'in-memory session cleared')
  assert.equal(readPending('u1', store).length, 1, 'per-user pending key still on disk')
  assert.ok(store.getItem(userKey(PENDING_BASE, 'u1')), 'pending key was never removed')
  assert.deepEqual(readPending('u2', store), [], 'another user cannot read it')
})

test('409 correction_limit is not retried', async () => {
  const store = new MemoryStore()
  markPending('u1', item('limit'), store)
  const limitApi = fakeApi({
    postResults: [{ ok: false, status: 409, code: 'correction_limit' }],
    listItems: [],
  })

  const first = await pushPending('u1', limitApi.api, store)
  assert.equal(first.synced, 0)
  assert.equal(limitApi.calls.post.length, 1, 'POST attempted once')
  const pending = readPending('u1', store)
  assert.equal(pending.length, 1, 'item kept locally, never lost')
  assert.equal(pending[0].retryable, false, 'marked non-retryable')

  // A later flush must not re-POST a non-retryable item (no infinite loop).
  const second = await pushPending('u1', limitApi.api, store)
  assert.equal(limitApi.calls.post.length, 1, 'no retry after correction_limit')
  assert.equal(second.limitRejected, 1)
})

test('server list longer than 200 is rendered in full', async () => {
  const wires = Array.from({ length: 250 }, (_, i) => ({
    id: `uuid-${i}`,
    original: `o${i}`,
    corrected: `c${i}`,
    explanation: '',
    saved_at: new Date(1000 + i).toISOString(),
  }))
  assert.equal(toLocalCorrections(wires).length, 250, 'no FE cap on the server list')

  const store = new MemoryStore()
  const api = fakeApi({ listItems: wires })
  await pushPending('u2', api.api, store)
  assert.equal(readUserCorrections('u2', store).length, 250, 'full server list replaces the local cache')
})

test('wire conversion keeps FE-only fields in extra and uses server ids', () => {
  const wire = toWire(item('x'))
  assert.equal(wire.id, undefined, 'sc_* client id is not sent as the server id')
  assert.equal(JSON.parse(wire.extra).clientId, 'sc_x')
  assert.equal(JSON.parse(wire.extra).turnId, 7)
  const back = fromWire({ id: 'server-uuid', ...wire })
  assert.equal(back.id, 'server-uuid', 'server uuid replaces the client id')
  assert.equal(back.turnId, 7, 'FE-only field restored from extra')
})

test('409 correction_limit from save() stays persisted as non-retryable through retryPending', async () => {
  const store = new MemoryStore()
  const previousWindow = globalThis.window
  globalThis.window = {
    localStorage: store,
    addEventListener() {},
    removeEventListener() {},
  }
  try {
    const mod = await import('../app/composables/useSavedCorrections.ts')
    const api = fakeApi({
      postResults: [{ ok: false, status: 409, code: 'correction_limit' }],
      listItems: [],
    })
    mod.setCurrentUser('limit-user')
    mod.setSyncApi(api.api)
    const { save, items } = mod.useSavedCorrections()

    const saved = save({ original: 'limit orig', corrected: 'limit corr' })
    assert.ok(saved)
    await new Promise((resolve) => setImmediate(resolve))

    assert.equal(saved.pending, false)
    assert.equal(saved.limitExceeded, true, 'badge visible immediately after save')
    const pending = readPending('limit-user', store)
    assert.equal(pending.length, 1, 'rejected item stays in the pending queue')
    assert.equal(pending[0].retryable, false, 'non-retryable')
    assert.equal(pending[0].item.limitExceeded, true, 'badge persisted on the queued item')
    assert.ok(items.value.some((i) => i.id === saved.id && i.limitExceeded === true))
    assert.ok(readUserCorrections('limit-user', store).some((i) => i.id === saved.id), 'still on disk')

    const postsBefore = api.calls.post.length
    const result = await mod.retryPending()
    assert.equal(api.calls.post.length, postsBefore, 'no retry POST after correction_limit')
    assert.equal(result.limitRejected, 1)
    assert.ok(
      readUserCorrections('limit-user', store).some((i) => i.id === saved.id),
      'hydration must not drop an item that is neither pending-retryable nor on the server'
    )
    assert.ok(items.value.some((i) => i.id === saved.id && i.limitExceeded === true), 'badge survives reload')
  } finally {
    if (previousWindow === undefined) delete globalThis.window
    else globalThis.window = previousWindow
  }
})
