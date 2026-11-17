import { ref } from 'vue'
import { warn } from '../utils/logger.ts'
import { MAX_SAVED_CORRECTIONS, normalizeSavedCorrections } from '../utils/savedCorrectionsStorage.ts'
import {
  readUserCorrections,
  writeUserCorrections,
  readPending,
} from '../utils/authStorage.ts'
import {
  createCorrectionsApi,
  markPending,
  markNonRetryable,
  unmarkPending,
  pushPending,
  setActiveUser,
  toWire,
  type CorrectionsApi,
  type PushResult,
} from '../utils/correctionsSync.ts'

export interface SavedCorrection {
  id: string
  original: string
  corrected: string
  explanation: string
  explanationId?: string
  category?: string
  whyWrong?: string
  rule?: string
  likely_stt_error?: boolean
  savedAt: number
  sessionId?: string
  // The conversation turn this correction came from, so a saved item can be
  // traced back to the bubble that produced it.
  turnId?: number
  // Set while a single-item POST is unsynced or was rejected at the 500 cap.
  pending?: boolean
  limitExceeded?: boolean
}

export const SAVED_CORRECTIONS_KEY = 'ziflo:saved-corrections:v1'

const items = ref<SavedCorrection[]>([])
let isInitialized = false
// Per-user namespacing: the cache key follows the logged-in user. Logout sets
// this to null (in-memory only) and leaves every disk key untouched.
let currentUserID: string | null = null
let syncApi: CorrectionsApi | null = null

function readStorage(): SavedCorrection[] {
  if (typeof window === 'undefined' || !window.localStorage) return []
  try {
    if (currentUserID) {
      const base = readUserCorrections(currentUserID)
      const pending = new Map(readPending(currentUserID).map((entry) => [entry.item.id, entry]))
      return base.map((item) => {
        const entry = pending.get(item.id)
        if (!entry) return item
        return {
          ...item,
          pending: entry.retryable,
          limitExceeded: !entry.retryable,
        }
      })
    }
    const raw = window.localStorage.getItem(SAVED_CORRECTIONS_KEY)
    if (!raw) return []
    // Shape-validate every item: an older or corrupt entry must be dropped,
    // not rendered with missing fields.
    return normalizeSavedCorrections(JSON.parse(raw))
  } catch (e) {
    warn('corrections.storage_read_failed', { err: String(e) })
    return []
  }
}

function writeStorage(newItems: SavedCorrection[]): void {
  if (typeof window === 'undefined' || !window.localStorage) return
  try {
    if (currentUserID) {
      writeUserCorrections(currentUserID, newItems)
    } else {
      window.localStorage.setItem(SAVED_CORRECTIONS_KEY, JSON.stringify(newItems))
    }
  } catch (e) {
    warn('corrections.storage_write_failed', { err: String(e) })
  }
}

function initIfClient(): void {
  if (isInitialized) return
  if (typeof window === 'undefined') return
  isInitialized = true
  items.value = readStorage()

  window.addEventListener('storage', (event) => {
    const key = event.key || ''
    if (
      key === SAVED_CORRECTIONS_KEY ||
      key.startsWith('ziflo.savedCorrections.') ||
      key.startsWith('ziflo.correctionsPending.')
    ) {
      items.value = readStorage()
    }
  })

  // Reconnect: retry anything still queued from an offline save.
  window.addEventListener('online', () => {
    if (currentUserID) void retryPending()
  })
}

/** Switch the active account. Never deletes disk keys (no-data-loss rule). */
function setCurrentUser(userID: string | null): void {
  const next = userID || null
  if (next === currentUserID) return
  currentUserID = next
  setActiveUser(next)
  items.value = readStorage()
}

function setSyncApi(api: CorrectionsApi | null): void {
  syncApi = api ?? createCorrectionsApi()
}

/** Retry the per-user pending queue and replace the local list with the full server list. */
async function retryPending(): Promise<PushResult | null> {
  if (!currentUserID || !syncApi) return null
  const result = await pushPending(currentUserID, syncApi)
  // pushPending wrote the hydrated list to disk; reload into in-memory state.
  items.value = readStorage()
  return result
}

/** Server wins: full server list (never capped to 200) plus still-pending items. */
function hydrateFromServer(serverItems: SavedCorrection[]): void {
  const pending = currentUserID ? readPending(currentUserID) : []
  const unsynced = pending.map((entry) => ({
    ...entry.item,
    pending: entry.retryable,
    limitExceeded: !entry.retryable,
  }))
  const updated = [...unsynced, ...serverItems]
  items.value = updated
  writeStorage(updated)
}

export function useSavedCorrections() {
  initIfClient()

  const isSaved = (original: string, corrected: string): boolean => {
    const origNorm = (original || '').trim().toLowerCase()
    const corrNorm = (corrected || '').trim().toLowerCase()
    return items.value.some(
      (item) =>
        item.original.trim().toLowerCase() === origNorm &&
        item.corrected.trim().toLowerCase() === corrNorm
    )
  }

  const findSaved = (original: string, corrected: string): SavedCorrection | undefined => {
    const origNorm = (original || '').trim().toLowerCase()
    const corrNorm = (corrected || '').trim().toLowerCase()
    return items.value.find(
      (item) =>
        item.original.trim().toLowerCase() === origNorm &&
        item.corrected.trim().toLowerCase() === corrNorm
    )
  }

  const save = (data: {
    original: string
    corrected: string
    explanation?: string
    explanationId?: string
    sessionId?: string
    category?: string
    whyWrong?: string
    rule?: string
    likely_stt_error?: boolean
    turnId?: number
  }): SavedCorrection | null => {
    // Tahap-2: STT-misheard items are never saved by default.
    if ((data as any).likely_stt_error === true || (data as any).likelySttError === true) {
      warn('corrections.rejected_stt_mishearing')
      return null
    }
    const existing = findSaved(data.original, data.corrected)
    if (existing) return existing

    const newItem: SavedCorrection = {
      id: `sc_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
      original: data.original.trim(),
      corrected: data.corrected.trim(),
      explanation: data.explanation?.trim() || data.whyWrong?.trim() || data.rule?.trim() || '',
      explanationId: data.explanationId?.trim(),
      ...(data.category ? { category: data.category } : {}),
      ...(data.whyWrong ? { whyWrong: data.whyWrong } : {}),
      ...(data.rule ? { rule: data.rule } : {}),
      savedAt: Date.now(),
      sessionId: data.sessionId,
      ...(typeof data.turnId === 'number' ? { turnId: data.turnId } : {}),
      ...(currentUserID ? { pending: true } : {}),
    }

    const updated = [newItem, ...items.value].slice(0, MAX_SAVED_CORRECTIONS)
    items.value = updated
    writeStorage(updated)

    // Ongoing saves use single-item POST regardless of the migration marker.
    if (currentUserID && syncApi) {
      const userID = currentUserID
      markPending(userID, newItem)
      void syncApi.postCorrection(toWire(newItem)).then((result) => {
        if (result.ok) {
          unmarkPending(userID, newItem.id)
          newItem.pending = false
        } else if (result.status === 409 && result.code === 'correction_limit') {
          // Keep it in the pending queue as non-retryable: hydration must not
          // drop an item that is on neither the server nor a retryable POST.
          markNonRetryable(userID, newItem)
          newItem.pending = false
          newItem.limitExceeded = true
        }
        // If the user logged out while the POST was in flight, never write
        // their item into the pre-auth key — the per-user key already has it.
        if (currentUserID === userID) writeStorage(items.value)
      })
    }
    return newItem
  }

  const remove = (idOrItem: string | { original: string; corrected: string }): void => {
    let updated: SavedCorrection[]
    let removed: SavedCorrection[] = []
    if (typeof idOrItem === 'string') {
      removed = items.value.filter((i) => i.id === idOrItem)
      updated = items.value.filter((i) => i.id !== idOrItem)
    } else {
      const origNorm = idOrItem.original.trim().toLowerCase()
      const corrNorm = idOrItem.corrected.trim().toLowerCase()
      removed = items.value.filter(
        (i) =>
          i.original.trim().toLowerCase() === origNorm &&
          i.corrected.trim().toLowerCase() === corrNorm
      )
      updated = items.value.filter(
        (i) =>
          !(
            i.original.trim().toLowerCase() === origNorm &&
            i.corrected.trim().toLowerCase() === corrNorm
          )
      )
    }
    items.value = updated
    writeStorage(updated)
    if (currentUserID) {
      for (const item of removed) unmarkPending(currentUserID, item.id)
      if (syncApi?.deleteCorrection) {
        for (const item of removed) {
          // Only server-assigned ids can be deleted server-side.
          if (!item.id.startsWith('sc_')) void syncApi.deleteCorrection(item.id)
        }
      }
    }
  }

  const toggle = (data: {
    original: string
    corrected: string
    explanation?: string
    explanationId?: string
    sessionId?: string
    category?: string
    whyWrong?: string
    rule?: string
    likely_stt_error?: boolean
    turnId?: number
  }): boolean => {
    if ((data as any).likely_stt_error === true || (data as any).likelySttError === true) {
      return false
    }
    if (isSaved(data.original, data.corrected)) {
      remove({ original: data.original, corrected: data.corrected })
      return false
    } else {
      const saved = save(data)
      return saved !== null
    }
  }

  const clear = (): void => {
    const removed = [...items.value]
    if (currentUserID && syncApi?.deleteCorrection) {
      for (const item of removed) {
        if (!item.id.startsWith('sc_')) void syncApi.deleteCorrection(item.id)
      }
    }
    items.value = []
    writeStorage([])
    if (currentUserID) {
      // Drop the pending queue too: an explicit clear is a deliberate delete.
      for (const item of removed) unmarkPending(currentUserID, item.id)
    }
  }

  return {
    items,
    save,
    remove,
    toggle,
    isSaved,
    findSaved,
    clear,
    setCurrentUser,
    setSyncApi,
    retryPending,
    hydrateFromServer,
  }
}

export { setCurrentUser, setSyncApi, retryPending, hydrateFromServer }
