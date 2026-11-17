/**
 * Corrections sync state machine (design §9).
 *
 * - Legacy key: claimed only by a confirmed bulk upload after /auth/me says
 *   the account is not migrated. No other path deletes it.
 * - Pending queue: items saved offline / after a failed POST stay in the
 *   per-user pending key (disk), survive logout, and are retried on the next
 *   successful flush. 409 correction_limit is non-retryable.
 * - Server wins: the full server list replaces the local list, with no FE cap.
 * Pure module: storage and network are injected, no Vue / Nuxt aliases.
 */
import type { SavedCorrection } from '../composables/useSavedCorrections.ts'
import type { KeyValueStore, PendingEntry } from './authStorage.ts'
import {
  readLegacy,
  clearLegacy,
  readPending,
  writePending,
  writeUserCorrections,
  setDismissedImport,
} from './authStorage.ts'
import { normalizeSavedCorrection } from './savedCorrectionsStorage.ts'

export interface WireCorrection {
  id?: string
  original: string
  corrected: string
  explanation?: string
  explanation_id?: string
  category?: string
  saved_at?: string
  extra?: string
}

export interface SyncFetchResponse {
  ok: boolean
  status: number
  json(): Promise<unknown>
}
export type SyncFetch = (url: string, init?: RequestInit) => Promise<SyncFetchResponse>

export interface WriteResult {
  ok: boolean
  status: number
  code?: string
  item?: WireCorrection
}
export interface BulkResult {
  ok: boolean
  status: number
  code?: string
  items?: WireCorrection[]
}

export interface CorrectionsApi {
  isMigrated(): Promise<boolean>
  listCorrections(): Promise<WireCorrection[] | null>
  postCorrection(item: WireCorrection): Promise<WriteResult>
  bulkUpsert(items: WireCorrection[]): Promise<BulkResult>
  deleteCorrection?(id: string): Promise<{ ok: boolean; status: number }>
}

const SYNC_HEADERS: Record<string, string> = {
  'X-Requested-With': 'Ziflo',
  Accept: 'application/json',
  'Content-Type': 'application/json',
}

/** Real fetch-backed API. Inject a fake SyncFetch in tests. */
export function createCorrectionsApi(fetchFn?: SyncFetch): CorrectionsApi {
  const f =
    fetchFn ??
    ((url, init) => globalThis.fetch(url, init) as unknown as Promise<SyncFetchResponse>)
  const request = async (url: string, init?: RequestInit) => {
    try {
      const res = await f(url, { ...init, headers: { ...SYNC_HEADERS, ...(init?.headers ?? {}) } })
      let payload: Record<string, unknown> | null = null
      try {
        payload = (await res.json()) as Record<string, unknown> | null
      } catch {
        payload = null
      }
      return { res, payload }
    } catch {
      return {
        res: { ok: false, status: 0, json: async () => null } as SyncFetchResponse,
        payload: null as Record<string, unknown> | null,
      }
    }
  }
  const errorCode = (p: Record<string, unknown> | null) =>
    typeof p?.code === 'string' ? p.code : undefined
  const wireList = (p: Record<string, unknown> | null): WireCorrection[] | null => {
    if (!p || !Array.isArray(p.corrections)) return null
    return p.corrections as WireCorrection[]
  }
  return {
    async isMigrated() {
      const { res, payload } = await request('/auth/me', { method: 'GET' })
      return res.ok && payload?.correctionsMigrated === true
    },
    async listCorrections() {
      const { res, payload } = await request('/me/corrections', { method: 'GET' })
      return res.ok ? wireList(payload) : null
    },
    async postCorrection(item) {
      const { res, payload } = await request('/me/corrections', {
        method: 'POST',
        body: JSON.stringify(item),
      })
      return { ok: res.ok, status: res.status, code: errorCode(payload), item }
    },
    async bulkUpsert(items) {
      const { res, payload } = await request('/me/corrections', {
        method: 'PUT',
        body: JSON.stringify({ items }),
      })
      return { ok: res.ok, status: res.status, code: errorCode(payload), items: wireList(payload) ?? undefined }
    },
    async deleteCorrection(id) {
      const { res } = await request(`/me/corrections/${encodeURIComponent(id)}`, { method: 'DELETE' })
      return { ok: res.ok, status: res.status }
    },
  }
}

/** FE item -> wire shape. FE-only fields (incl. the sc_* id) live in extra. */
export function toWire(item: SavedCorrection): WireCorrection {
  const extra: Record<string, unknown> = {}
  if (item.whyWrong) extra.whyWrong = item.whyWrong
  if (item.rule) extra.rule = item.rule
  if (item.sessionId) extra.sessionId = item.sessionId
  if (typeof item.turnId === 'number') extra.turnId = item.turnId
  extra.clientId = item.id
  const wire: WireCorrection = {
    original: item.original,
    corrected: item.corrected,
    explanation: item.explanation || '',
    extra: JSON.stringify(extra),
  }
  if (item.explanationId) wire.explanation_id = item.explanationId
  if (item.category) wire.category = item.category
  return wire
}

/** Wire shape -> FE item. Server uuid replaces the sc_* client id. */
export function fromWire(wire: WireCorrection): SavedCorrection | null {
  if (!wire || typeof wire.original !== 'string' || typeof wire.corrected !== 'string') return null
  let extra: Record<string, unknown> = {}
  if (wire.extra) {
    try {
      const parsed = JSON.parse(wire.extra)
      if (parsed && typeof parsed === 'object') extra = parsed as Record<string, unknown>
    } catch {
      extra = {}
    }
  }
  const savedAt = wire.saved_at ? Date.parse(wire.saved_at) : NaN
  const item: SavedCorrection = {
    id: wire.id || (typeof extra.clientId === 'string' ? extra.clientId : `srv_${Date.now()}`),
    original: wire.original,
    corrected: wire.corrected,
    explanation: wire.explanation || '',
    savedAt: Number.isFinite(savedAt) ? savedAt : Date.now(),
  }
  if (wire.explanation_id) item.explanationId = wire.explanation_id
  if (wire.category) item.category = wire.category
  if (typeof extra.whyWrong === 'string') item.whyWrong = extra.whyWrong
  if (typeof extra.rule === 'string') item.rule = extra.rule
  if (typeof extra.sessionId === 'string') item.sessionId = extra.sessionId
  if (typeof extra.turnId === 'number') item.turnId = extra.turnId
  return item
}

/** Server list -> local list. Deliberately NO 200-item cap: server wins in full. */
export function toLocalCorrections(wires: WireCorrection[]): SavedCorrection[] {
  const out: SavedCorrection[] = []
  for (const wire of wires) {
    const item = fromWire(wire)
    if (item) out.push(item)
  }
  return out
}

// Logout clears in-memory session state only; the queue lives on disk in
// per-user keys, so it survives by design.
let activeUserID: string | null = null
export function setActiveUser(userID: string | null): void {
  activeUserID = userID || null
}
export function clearSyncMemory(): void {
  activeUserID = null
}
export function pendingForActive(store?: KeyValueStore | null): PendingEntry[] {
  return activeUserID ? readPending(activeUserID, store) : []
}

/** Queue one unsynced item for later retry. Deduped by item id. */
export function markPending(userID: string, item: SavedCorrection, store?: KeyValueStore | null): void {
  if (!userID) return
  const pending = readPending(userID, store)
  if (pending.some((entry) => entry.item.id === item.id)) return
  pending.unshift({ item, retryable: true })
  writePending(userID, pending, store)
}

/**
 * A 409 correction_limit entry stays in the queue so the hydration step never
 * drops the item (it is on neither the server nor a retryable POST). It is
 * marked non-retryable and keeps its limitExceeded badge.
 */
export function nonRetryableEntry(item: SavedCorrection): PendingEntry {
  return { item: { ...item, limitExceeded: true }, retryable: false }
}

/** Upsert a non-retryable item into the per-user pending queue. */
export function markNonRetryable(
  userID: string,
  item: SavedCorrection,
  store?: KeyValueStore | null
): void {
  if (!userID) return
  const pending = readPending(userID, store).filter((entry) => entry.item.id !== item.id)
  pending.unshift(nonRetryableEntry(item))
  writePending(userID, pending, store)
}

export function unmarkPending(userID: string, id: string, store?: KeyValueStore | null): void {
  if (!userID) return
  writePending(
    userID,
    readPending(userID, store).filter((entry) => entry.item.id !== id),
    store
  )
}

export interface PushResult {
  attempted: number
  synced: number
  retryable: number
  limitRejected: number
  serverItems: SavedCorrection[] | null
}

/**
 * Retry pending single-item POSTs, then hydrate the full server list.
 * A 409 correction_limit is non-retryable: the item stays on disk but is
 * never POSTed again. Other failures keep the item retryable.
 */
export async function pushPending(
  userID: string,
  api: CorrectionsApi,
  store?: KeyValueStore | null
): Promise<PushResult> {
  const pending = readPending(userID, store)
  const remaining: PendingEntry[] = []
  let synced = 0
  let limitRejected = 0

  for (const entry of pending) {
    if (!entry.retryable) {
      limitRejected++
      remaining.push(entry)
      continue
    }
    const result = await api.postCorrection(toWire(entry.item))
    if (result.ok) {
      synced++
      continue
    }
    if (result.status === 409 && result.code === 'correction_limit') {
      limitRejected++
      remaining.push(nonRetryableEntry(entry.item))
      continue
    }
    remaining.push(entry)
  }
  writePending(userID, remaining, store)

  let serverItems: SavedCorrection[] | null = null
  const wires = await api.listCorrections()
  if (wires) {
    serverItems = toLocalCorrections(wires)
    const unsynced = remaining.map((entry) => ({
      ...entry.item,
      pending: entry.retryable,
      limitExceeded: !entry.retryable,
    }))
    writeUserCorrections(userID, [...unsynced, ...serverItems], store)
  }
  return {
    attempted: pending.length,
    synced,
    retryable: remaining.filter((entry) => entry.retryable).length,
    limitRejected,
    serverItems,
  }
}

export type MigrationStatus =
  | 'absent'
  | 'migrated'
  | 'declined'
  | 'declined-dismissed'
  | 'untouched'
  | 'already-migrated'
  | 'failed'

export interface MigrationResult {
  status: MigrationStatus
  count: number
}

export interface MigrationDecision {
  import: boolean
  dontAsk?: boolean
}

/**
 * The whole §9 state table. The legacy key is deleted only after a 2xx bulk
 * PUT; declines and already-migrated accounts leave it untouched.
 */
export async function migrate(
  userID: string,
  api: CorrectionsApi,
  decision: MigrationDecision,
  store?: KeyValueStore | null
): Promise<MigrationResult> {
  const legacy = readLegacy(store)
  if (!legacy || legacy.length === 0) return { status: 'absent', count: 0 }

  const migrated = await api.isMigrated()
  if (migrated) return { status: 'untouched', count: legacy.length }

  if (!decision.import) {
    if (decision.dontAsk) setDismissedImport(userID, store)
    return {
      status: decision.dontAsk ? 'declined-dismissed' : 'declined',
      count: legacy.length,
    }
  }

  const result = await api.bulkUpsert(legacy.slice(0, 200).map(toWire))
  if (result.ok) {
    const serverItems = result.items ? toLocalCorrections(result.items) : legacy
    writeUserCorrections(userID, serverItems, store)
    clearLegacy(store)
    return { status: 'migrated', count: serverItems.length }
  }
  if (result.status === 409 && result.code === 'already_migrated') {
    return { status: 'already-migrated', count: legacy.length }
  }
  return { status: 'failed', count: legacy.length }
}
