// Per-turn enhancement dogfooding log (single-user, local-only).
//
// Records whether the learner expanded, dismissed or ignored the style
// ("More natural") card for each turn that carried one. Rows identify the
// turn only: turn id, action, alternative count, whether a correction was
// also shown, timestamp. No sentence text, no alternatives, no error spans
// are ever stored here by construction (the entry type has no text field).
//
// Storage is the device's localStorage (`ziflo.enhancementDogfood.v1`), which
// is local and never committed. Review flow: paste the exported JSON into
// tools/feedback-eval/dogfood/<name>.json (gitignored) — see that README.

export type DogfoodAction = 'expanded' | 'dismissed' | 'ignored'

export interface DogfoodEntry {
  /** Client turn id (turnId ?? message id). Identifies the turn, nothing more. */
  turn: number
  action: DogfoodAction
  /** How many alternatives the card showed. */
  alts: number
  /** Whether a correction card was shown alongside. */
  corrected: boolean
  /** Unix ms. */
  ts: number
}

export const DOGFOOD_KEY = 'ziflo.enhancementDogfood.v1'
export const DOGFOOD_CAP = 500

export interface DogfoodPersist {
  load(): DogfoodEntry[]
  save(entries: DogfoodEntry[]): void
}

const memoryPersist = (): DogfoodPersist => {
  let rows: DogfoodEntry[] = []
  return {
    load: () => rows.slice(),
    save: (entries) => {
      rows = entries.slice()
    },
  }
}

const storagePersist = (): DogfoodPersist => {
  if (typeof window === 'undefined' || !window.localStorage) return memoryPersist()
  return {
    load: () => {
      try {
        const raw = window.localStorage.getItem(DOGFOOD_KEY)
        if (!raw) return []
        const parsed = JSON.parse(raw)
        return Array.isArray(parsed) ? parsed.filter((e) => typeof e?.turn === 'number' && typeof e?.action === 'string') : []
      } catch {
        return []
      }
    },
    save: (entries) => {
      try {
        window.localStorage.setItem(DOGFOOD_KEY, JSON.stringify(entries))
      } catch {
        // Private mode / quota: the log simply does not survive a reload.
      }
    },
  }
}

export interface DogfoodTracker {
  /** A card was shown for this turn. Starts the ignored clock. */
  shown(turn: number, alts: number, corrected: boolean): void
  /** The learner expanded (opened Why) or dismissed (hid) the card. First action wins. */
  interacted(turn: number, action: 'expanded' | 'dismissed'): void
  /** Mark shown-but-untouched turns older than currentTurn as ignored. */
  sweep(currentTurn: number): void
  entries(): DogfoodEntry[]
  clear(): void
}

/** Pure tracker; inject clock + persistence so tests run without a browser. */
export function createDogfoodTracker(now: () => number = Date.now, persist: DogfoodPersist = storagePersist()): DogfoodTracker {
  const logged = new Set<number>()
  const pending = new Map<number, { alts: number; corrected: boolean }>()

  const flush = () => {
    const rows = persist.load()
    persist.save(rows.slice(-DOGFOOD_CAP))
  }

  const append = (entry: DogfoodEntry) => {
    if (logged.has(entry.turn)) return
    logged.add(entry.turn)
    pending.delete(entry.turn)
    const rows = persist.load()
    rows.push(entry)
    persist.save(rows.slice(-DOGFOOD_CAP))
  }

  // Rebuild the logged set from storage so a reload never double-logs.
  for (const e of persist.load()) logged.add(e.turn)

  return {
    shown(turn, alts, corrected) {
      if (logged.has(turn) || pending.has(turn)) return
      pending.set(turn, { alts, corrected })
      flush()
    },
    interacted(turn, action) {
      const meta = pending.get(turn)
      if (logged.has(turn)) return
      append({ turn, action, alts: meta?.alts ?? 0, corrected: meta?.corrected ?? false, ts: now() })
    },
    sweep(currentTurn) {
      for (const [turn, meta] of pending) {
        if (turn < currentTurn) append({ turn, action: 'ignored', alts: meta.alts, corrected: meta.corrected, ts: now() })
      }
    },
    entries: () => persist.load(),
    clear() {
      logged.clear()
      pending.clear()
      persist.save([])
    },
  }
}

/** Device singleton used by the session + panel. */
export const enhancementDogfood: DogfoodTracker = createDogfoodTracker()

/** Console export for review: copy(localStorage.getItem('ziflo.enhancementDogfood.v1')). */
export function dogfoodExportName(d = new Date()): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `dogfood-${d.getFullYear()}${pad(d.getMonth() + 1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}.json`
}
