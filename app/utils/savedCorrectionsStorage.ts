/**
 * Shape validation for corrections persisted in localStorage.
 *
 * The stored list outlives a release, so an older or corrupt item must be
 * dropped instead of reaching the UI with missing fields. Pure module: no Vue,
 * no DOM, so node:test can exercise it directly.
 */
import type { SavedCorrection } from '../composables/useSavedCorrections.ts'

export const MAX_SAVED_CORRECTIONS = 200

function optString(v: unknown): string | undefined {
  return typeof v === 'string' ? v : undefined
}

function optNumber(v: unknown): number | undefined {
  return typeof v === 'number' && Number.isFinite(v) ? v : undefined
}

function optBoolean(v: unknown): boolean | undefined {
  return typeof v === 'boolean' ? v : undefined
}

/** Returns a cleaned item, or null when required fields are missing. */
export function normalizeSavedCorrection(raw: unknown): SavedCorrection | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  const r = raw as Record<string, unknown>
  if (typeof r.id !== 'string' || r.id === '') return null
  if (typeof r.original !== 'string' || typeof r.corrected !== 'string') return null

  const item: SavedCorrection = {
    id: r.id,
    original: r.original,
    corrected: r.corrected,
    explanation: typeof r.explanation === 'string' ? r.explanation : '',
    savedAt: optNumber(r.savedAt) ?? 0,
  }
  const explanationId = optString(r.explanationId)
  if (explanationId !== undefined) item.explanationId = explanationId
  const category = optString(r.category)
  if (category !== undefined) item.category = category
  const whyWrong = optString(r.whyWrong)
  if (whyWrong !== undefined) item.whyWrong = whyWrong
  const rule = optString(r.rule)
  if (rule !== undefined) item.rule = rule
  const likelySttError = optBoolean(r.likely_stt_error)
  if (likelySttError !== undefined) item.likely_stt_error = likelySttError
  const sessionId = optString(r.sessionId)
  if (sessionId !== undefined) item.sessionId = sessionId
  const turnId = optNumber(r.turnId)
  if (turnId !== undefined) item.turnId = turnId
  return item
}

/** Validates a whole stored list and caps it. Non-arrays yield []. */
export function normalizeSavedCorrections(raw: unknown): SavedCorrection[] {
  if (!Array.isArray(raw)) return []
  const out: SavedCorrection[] = []
  for (const entry of raw) {
    if (out.length >= MAX_SAVED_CORRECTIONS) break
    const item = normalizeSavedCorrection(entry)
    if (item) out.push(item)
  }
  return out
}
