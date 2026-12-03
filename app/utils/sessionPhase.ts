/**
 * Conversation phase machine (P3.12).
 *
 * The header used to read a static "Ready" and only switched because several
 * booleans were recombined at render time. Here the phase is explicit: one
 * small machine fed by real Gemini Live events, so every surface (header, mic,
 * captions) reads the same state and transitions are legal by construction.
 *
 * Events, in the order the wire produces them:
 *   connect    - startCall began (status 'connecting')
 *   connected  - server reported listening for the first time
 *   user_speech- the client opened a turn (mic capture / typed send)
 *   user_done  - the turn closed (activityEnd / text sent)
 *   kai_audio  - the first output audio chunk of a reply
 *   kai_done   - turn_complete, or playout drained
 *   reconnect  - server dropped and is resuming
 *   fail       - fatal error
 *   reset      - call ended
 */

import { t } from './i18n.ts'

export type SessionPhase =
  | 'idle'
  | 'ready'
  | 'listening'
  | 'thinking'
  | 'speaking'
  | 'reconnecting'
  | 'error'

export type PhaseEvent =
  | 'connect'
  | 'connected'
  | 'user_speech'
  | 'user_done'
  | 'tutor_audio'
  | 'tutor_done'
  | 'reconnect'
  | 'fail'
  | 'reset'

/** Phases in which a live conversation exists. */
export const LIVE_PHASES: ReadonlySet<SessionPhase> = new Set<SessionPhase>([
  'ready',
  'listening',
  'thinking',
  'speaking',
  'reconnecting',
])

/**
 * Legal transitions. A phase may only be reached through an event listed here,
 * which is what makes "Reconnecting never flashes Listening" and "Thinking
 * cannot appear before a turn exists" structural rather than a matter of
 * ordering the assignments correctly in a component.
 */
const TRANSITIONS: Record<SessionPhase, Partial<Record<PhaseEvent, SessionPhase>>> = {
  idle: { connect: 'ready', reset: 'idle' },
  ready: {
    user_speech: 'listening',
    connected: 'ready',
    reconnect: 'reconnecting',
    fail: 'error',
    reset: 'idle',
  },
  listening: {
    user_done: 'thinking',
    tutor_audio: 'speaking',
    reconnect: 'reconnecting',
    fail: 'error',
    reset: 'idle',
  },
  thinking: {
    tutor_audio: 'speaking',
    tutor_done: 'ready',
    user_speech: 'listening',
    reconnect: 'reconnecting',
    fail: 'error',
    reset: 'idle',
  },
  speaking: {
    tutor_done: 'ready',
    user_speech: 'listening',
    reconnect: 'reconnecting',
    fail: 'error',
    reset: 'idle',
  },
  reconnecting: {
    connected: 'ready',
    user_speech: 'listening',
    fail: 'error',
    reset: 'idle',
  },
  error: { reset: 'idle', connect: 'ready' },
}

/** Apply one event. Unknown transitions keep the current phase. */
export function nextPhase(current: SessionPhase, event: PhaseEvent): SessionPhase {
  return TRANSITIONS[current][event] ?? current
}

/** Human label per phase, used by the header and the mic caption. */
export function phaseLabel(phase: SessionPhase, character = 'Tutor'): string {
  switch (phase) {
    case 'listening':
      return t('status.listening')
    case 'thinking':
      return t('status.thinking')
    case 'speaking':
      return t('status.speaking', { persona: character })
    case 'reconnecting':
      return t('status.reconnecting')
    case 'error':
      return t('status.error')
    case 'ready':
    case 'idle':
    default:
      return t('status.ready')
  }
}

/** Dot styling per phase (never red except for a real capture or an error). */
export function phaseDot(phase: SessionPhase): string {
  switch (phase) {
    case 'listening':
      return 'bg-rose-600 animate-pulse'
    case 'thinking':
      return 'bg-amber-500 animate-pulse'
    case 'speaking':
      return 'bg-sky-500 animate-pulse'
    case 'reconnecting':
      return 'bg-amber-400 animate-pulse'
    case 'error':
      return 'bg-rose-600'
    case 'ready':
    case 'idle':
    default:
      return 'bg-ink-muted'
  }
}

/** Short helper line under the mic. */
export function phaseCaption(phase: SessionPhase, character = 'Tutor'): string {
  switch (phase) {
    case 'listening':
      return t('status.listening')
    case 'thinking':
      return t('status.thinking')
    case 'speaking':
      return t('status.speaking', { persona: character })
    case 'reconnecting':
      return t('status.reconnecting')
    case 'error':
      return t('status.caption.error')
    default:
      return t('status.caption.ready')
  }
}

/**
 * Map a phase onto the legacy ScreenState vocabulary so components that still
 * consume it keep one source of truth during migration.
 */
export function phaseToScreenState(phase: SessionPhase): 'idle' | 'recording' | 'processing' | 'speaking' | 'feedback' {
  switch (phase) {
    case 'listening':
      return 'recording'
    case 'thinking':
      return 'processing'
    case 'speaking':
      return 'speaking'
    default:
      return 'idle'
  }
}
