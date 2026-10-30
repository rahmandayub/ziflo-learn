import { ref } from 'vue'

export interface SavedCorrection {
  id: string
  original: string
  corrected: string
  explanation: string
  explanationId?: string
  savedAt: number
  sessionId?: string
}

export const SAVED_CORRECTIONS_KEY = 'ziflo:saved-corrections:v1'
export const MAX_SAVED_CORRECTIONS = 200

const items = ref<SavedCorrection[]>([])
let isInitialized = false

function readStorage(): SavedCorrection[] {
  if (typeof window === 'undefined' || !window.localStorage) return []
  try {
    const raw = window.localStorage.getItem(SAVED_CORRECTIONS_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed : []
  } catch (e) {
    console.warn('[useSavedCorrections] Failed to read localStorage:', e)
    return []
  }
}

function writeStorage(newItems: SavedCorrection[]): void {
  if (typeof window === 'undefined' || !window.localStorage) return
  try {
    window.localStorage.setItem(SAVED_CORRECTIONS_KEY, JSON.stringify(newItems))
  } catch (e) {
    console.warn('[useSavedCorrections] Failed to write localStorage:', e)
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
  }): SavedCorrection => {
    const existing = findSaved(data.original, data.corrected)
    if (existing) return existing

    const newItem: SavedCorrection = {
      id: `sc_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
      original: data.original.trim(),
      corrected: data.corrected.trim(),
      explanation: data.explanation?.trim() || '',
      explanationId: data.explanationId?.trim(),
      savedAt: Date.now(),
      sessionId: data.sessionId,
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
  }): boolean => {
    if (isSaved(data.original, data.corrected)) {
      remove({ original: data.original, corrected: data.corrected })
      return false
    } else {
      save(data)
      return true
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

