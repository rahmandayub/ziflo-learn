// Tap-to-talk timing rules, kept pure so they can be unit-tested without a
// browser. `useLiveSession` feeds them the clock on every mic chunk.
//
// Invariant: silence timers are NEVER armed before the first voiced chunk.
// A tap that captures no voice must cancel, not become a turn Kai answers.

/** Second toggle inside this window is ignored (double-tap guard). */
export const TAP_TOGGLE_DEBOUNCE_MS = 250
/** Silence after speech before we warn "Still there?". */
export const TAP_WARNING_MS = 3000
/** Silence after speech before the turn is sent automatically. */
export const TAP_SILENCE_MS = 4000
/** No voiced chunk at all after this long -> cancel (no network turn). */
export const TAP_NO_SPEECH_MS = 8000
/** Tap started while tutor spoke but never barge-in loud -> cancel. */
export const TAP_BARGE_NO_SPEECH_MS = 2000
/** Hard cap: auto-send whatever was captured. */
export const TAP_MAX_RECORD_MS = 60000

export type TapTick =
  | 'warn'
  | 'end-silence'
  | 'cancel-no-speech'
  | 'cancel-barge-silence'
  | 'end-max'
  | null

/**
 * Decide what the tap turn should do for this chunk.
 *
 * @param now        current timestamp (ms)
 * @param startedAt  when the tap started (ms)
 * @param lastVoiceAt timestamp of the last voiced chunk, 0 = none yet
 * @param overKai    the tap started while Kai was speaking
 */
export function evaluateTapTick(input: {
  now: number
  startedAt: number
  lastVoiceAt: number
  overKai: boolean
}): TapTick {
  const { now, startedAt, lastVoiceAt, overKai } = input
  const sinceStart = now - startedAt

  if (sinceStart >= TAP_MAX_RECORD_MS) return 'end-max'

  // No speech yet: only the no-speech guards apply, never the silence ones.
  if (lastVoiceAt <= 0) {
    if (overKai && sinceStart >= TAP_BARGE_NO_SPEECH_MS) return 'cancel-barge-silence'
    if (sinceStart >= TAP_NO_SPEECH_MS) return 'cancel-no-speech'
    return null
  }

  const silence = now - lastVoiceAt
  if (silence >= TAP_SILENCE_MS) return 'end-silence'
  if (silence >= TAP_WARNING_MS) return 'warn'
  return null
}
