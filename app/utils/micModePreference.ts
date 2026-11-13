/**
 * Initial microphone mode (P3.13).
 *
 * Hands-free is the right default on a phone: holding a button while speaking
 * is awkward one-handed, and the client already runs its own VAD for
 * `open_mic` (speech gate + auto turn-end after silence). Desktop keeps
 * push-to-talk, where holding Space or the mic is natural and barge-in is
 * deliberate.
 *
 * `micMode` is deliberately never persisted: a stored 'text' value would strand
 * a returning user in typing mode. The default is therefore recomputed per
 * session, and an explicit user choice within the session always wins.
 */

import type { MicMode } from '../composables/useLiveSession'
import { t } from './i18n.ts'

/** True when the device is primarily touch-driven. */
export function isTouchFirstEnvironment(input: {
  coarsePointer?: boolean
  maxTouchPoints?: number
}): boolean {
  return input.coarsePointer === true || (input.maxTouchPoints ?? 0) > 0
}

/**
 * Pick the starting mode. `stored` is only consulted for a *deliberate*
 * preference; it can never be 'text'.
 */
export function defaultMicMode(input: {
  coarsePointer?: boolean
  maxTouchPoints?: number
  stored?: string | null
}): MicMode {
  if (input.stored === 'open_mic' || input.stored === 'push_to_talk') return input.stored
  return isTouchFirstEnvironment(input) ? 'open_mic' : 'push_to_talk'
}

/** Copy for the settings control, so the trade-off is stated where it is chosen. */
export function micModeDescription(mode: MicMode): string {
  switch (mode) {
    case 'open_mic':
      return t('micMode.open_mic')
    case 'push_to_talk':
      return t('micMode.push_to_talk')
    case 'text':
      return t('micMode.text')
    default:
      return ''
  }
}
