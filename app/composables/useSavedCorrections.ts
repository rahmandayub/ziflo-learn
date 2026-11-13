import { ref } from 'vue'
import { warn } from '~/utils/logger'
import { MAX_SAVED_CORRECTIONS, normalizeSavedCorrections } from '~/utils/savedCorrectionsStorage'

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
}

export const SAVED_CORRECTIONS_KEY = 'ziflo:saved-corrections:v1'

const items = ref<SavedCorrection[]>([])
let isInitialized = false

function readStorage(): SavedCorrection[] {
  if (typeof window === 'undefined' || !window.localStorage) return []
  try {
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
    window.localStorage.setItem(SAVED_CORRECTIONS_KEY, JSON.stringify(newItems))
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
    if (event.key === SAVED_CORRECTIONS_KEY) {
      items.value = readStorage()
    }
  })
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
    }

    const updated = [newItem, ...items.value].slice(0, MAX_SAVED_CORRECTIONS)
    items.value = updated
    writeStorage(updated)
    return newItem
  }

  const remove = (idOrItem: string | { original: string; corrected: string }): void => {
    let updated: SavedCorrection[]
    if (typeof idOrItem === 'string') {
      updated = items.value.filter((i) => i.id !== idOrItem)
    } else {
      const origNorm = idOrItem.original.trim().toLowerCase()
      const corrNorm = idOrItem.corrected.trim().toLowerCase()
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
    items.value = []
    writeStorage([])
  }

  return {
    items,
    save,
    remove,
    toggle,
    isSaved,
    findSaved,
    clear,
  }
}

