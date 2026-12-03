import { ref, computed, watch } from 'vue'
import { useAudioRecorder } from './useAudioRecorder'
import { useAudioPlayer } from './useAudioPlayer'
import {
  parseAndValidateAnalysis,
  isMetaUtterance,
  parseEnhancement,
  type TurnAnalysis,
  type TurnEnhancement,
} from '~/utils/analysisValidator'
import {
  decideCorrection,
  createTurnCorrection,
  type TurnCorrection,
} from '~/utils/correctionStore'
import {
  CORRECTION_WINDOW_MS,
  TRANSCRIPT_SETTLE_MS,
} from '~/utils/correctionLimits'
import { WS_CLOSE_GOING_AWAY, reconnectDelayMs, shouldAttemptReconnect } from '~/utils/wsReconnect'
import { defaultMicMode } from '~/utils/micModePreference'
import {
  nextPhase,
  phaseLabel,
  phaseDot,
  type PhaseEvent,
  type SessionPhase,
} from '~/utils/sessionPhase'
import { evaluateTapTick } from '~/utils/tapTimers'
import { enhancementDogfood } from '~/utils/enhancementDogfood'
import { debug, info, warn, error, setSession, setTurn } from '~/utils/logger'
import { t } from '~/utils/i18n'
import { useAuth } from './useAuth'

export type SessionStatus = 'idle' | 'connecting' | 'reconnecting' | 'listening' | 'speaking' | 'error'

export type ConversationState =
  | 'idle'
  | 'muted'
  | 'listening'
  | 'thinking'
  | 'ai_speaking'
  | 'connecting'
  | 'reconnecting'
  | 'error'

export type MicMode = 'open_mic' | 'push_to_talk' | 'text'
// Gesture for push_to_talk. Orthogonal to MicMode on purpose: the turn state
// machine keys off isTalking edges, so tap mode reuses it verbatim.
export type TalkTrigger = 'hold' | 'tap'
export type FeedbackStatus =
  | 'pending'
  | 'good'
  | 'corrected'
  | 'not_applicable'
  // The feedback step produced no verdict: the tool never fired, the payload
  // was empty, or it never arrived inside the window. This is deliberately
  // NOT 'good' — showing "Looks good" here would tell the learner their
  // sentence was correct when we simply do not know. The panel renders this
  // as a neutral, silent marker.
  | 'unavailable'

export const TALK_TRIGGER_KEY = 'ziflo.talkTrigger'
// Per-user "Style suggestions" toggle (Phase 4). Default OFF. Persisted on
// the device; sent as ?style=1 so the backend gates the enhancement pass.
export const STYLE_SUGGESTIONS_KEY = 'ziflo.styleSuggestions'

/** Read the persisted style toggle. Missing/invalid -> false (OFF). */
export function readStoredStyleSuggestions(): boolean {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return false
    return window.localStorage.getItem(STYLE_SUGGESTIONS_KEY) === '1'
  } catch {
    return false
  }
}

export function writeStoredStyleSuggestions(on: boolean) {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return
    window.localStorage.setItem(STYLE_SUGGESTIONS_KEY, on ? '1' : '0')
  } catch {
    // Private mode / quota: the choice simply does not survive a reload.
  }
}
// Only an explicit voice-mode choice is persisted. 'text' never is.
export const MIC_MODE_KEY = 'ziflo.micMode'

/** Read a deliberately stored voice mode. Missing/invalid/unavailable -> null. */
export function readStoredMicMode(): MicMode | null {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return null
    const raw = window.localStorage.getItem(MIC_MODE_KEY)
    return raw === 'open_mic' || raw === 'push_to_talk' ? raw : null
  } catch {
    return null
  }
}

export function writeStoredMicMode(value: MicMode) {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return
    if (value === 'text') return
    window.localStorage.setItem(MIC_MODE_KEY, value)
  } catch {
    // Private mode / quota: the choice simply does not survive a reload.
  }
}

/** Read the persisted gesture. Invalid/missing/unavailable -> 'hold'. */
export function readStoredTalkTrigger(): TalkTrigger {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return 'hold'
    const raw = window.localStorage.getItem(TALK_TRIGGER_KEY)
    return raw === 'tap' ? 'tap' : 'hold'
  } catch {
    return 'hold'
  }
}

export function writeStoredTalkTrigger(value: TalkTrigger) {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return
    window.localStorage.setItem(TALK_TRIGGER_KEY, value)
  } catch {
    // Private mode / quota: the setting simply does not survive a reload.
  }
}

export interface TurnSuggestions {
  stage_1?: Array<{ text: string }>
  stage_2?: Array<{ text: string }>
  stage_3?: Array<{ text: string }>
}

export type ChatMsg = {
  id: number
  role: 'tutor' | 'user' | 'system'
  text: string
  streaming: boolean
  // The turn this bubble belongs to (client-minted, echoed by the server).
  // Corrections and late transcript pieces attach by this id, never by
  // position, so an out-of-order arrival cannot land on the wrong bubble.
  // Kai bubbles carry it too: answer text that arrives after a finalize
  // (turn_complete, interruption) still belongs to the same turn.
  turnId?: number
  // True when this Kai bubble was cut off by an interruption. The cut is
  // marked visibly with an ellipsis; a restart afterwards continues this
  // same bubble instead of opening an unrelated new one.
  interrupted?: boolean
  // True once the turn's transcript has stopped moving. Grammar feedback is
  // held until then, so a correction can never describe a cut-off fragment.
  transcriptFinal?: boolean
  isVoice?: boolean
  // In-flight voice capture lives off-screen until the first transcript word
  // lands. While true the message is bookkeeping state, never rendered —
  // this is what makes a noise-only hold structurally unable to paint a
  // "Voice note" pill.
  hidden?: boolean
  analysis?: TurnAnalysis
  // The full, turn-bound correction record (P0). `correction` below is the
  // legacy compact form kept for older consumers.
  turnCorrection?: TurnCorrection
  correction?: {
    original: string
    replacement: string
    category?: string
  }
  feedback?: string
  feedbackDismissed?: boolean
  feedbackStatus?: FeedbackStatus
  assisted?: boolean
  // Enhancement layer (feedback profile v2). Present even when the sentence is
  // grammatically correct: it answers "would a native speaker say it this way?"
  // rather than "is it wrong?". Absent on the v1 payload, so old servers render
  // exactly as before.
  enhancement?: TurnEnhancement
  // True while the correction is on screen but the enhancement has not
  // arrived yet. The panel shows a lightweight placeholder instead of an
  // empty gap, then fills in. Cleared when the enhancement lands or when the
  // turn is resolved without one.
  enhancementPending?: boolean
}

export const INITIAL_CONVERSATION_MESSAGES: ChatMsg[] = [
  {
    id: 1,
    role: 'tutor',
    text: 'Nice! So, what did you do yesterday?',
    streaming: false,
  },
  {
    id: 2,
    role: 'user',
    text: 'Yesterday I go to the market with my friend.',
    streaming: false,
    correction: {
      original: 'go',
      replacement: 'went',
    },
    feedback: "Try 'went' for past actions",
    feedbackStatus: 'corrected',
  },
  {
    id: 3,
    role: 'tutor',
    text: 'Oh, fun! What did you buy there?',
    streaming: false,
  },
]

export const GREETING_TEXT = "Hi! What would you like to talk about today?"
export const VOICE_PLACEHOLDER = ''
export const MAX_BUBBLE_CHARS = 1000
export const MAX_BUBBLES = 100
// How long an empty voice placeholder may wait for its transcript before we
// sweep it. A noise-only turn gets no server answer at all (no transcript, no
// turn_complete), so without this bound the "Voice note" pill pulses forever.
export const EMPTY_VOICE_TTL_MS = 8000
// A PTT hold only counts as a turn after sustained voice energy: isolated
// noise spikes must not open a bubble or end a turn. One chunk is ~80ms.
export const MIN_PTT_VOICED_CHUNKS = 3
export const MIN_SPEECH_RMS = 0.03

export const PERSONA_OPTIONS = ['Kai', 'Elena', 'Kenji'] as const
export const VOICE_OPTIONS = ['Aoede', 'Charon', 'Fenrir', 'Kore', 'Puck'] as const

export const SURPRISE_TOPIC_LABEL = 'Surprise me'

// Stable server error codes -> user-facing copy. The browser never displays the
// server's raw message: provider prose can change without warning, and it may
// carry internals (DEBUGGING-STANDARDS ERR-3). An unknown code falls back to a
// generic sentence rather than leaking the payload.
export const ERROR_MESSAGES: Record<string, string> = {
  upstream_unavailable: 'Could not reach the tutor service. Please retry.',
  upstream_error: 'The tutor service rejected the request. Please restart the call.',
  upstream_rate_limited: 'The tutor is busy right now. Please wait a moment and keep talking.',
  upstream_invalid_key: 'The tutor service key is invalid. Please check the key in settings and try again.',
  upstream_quota_or_billing: 'The tutor service quota is exhausted or billing is disabled. Please check billing and try again.',
  upstream_model_not_available: 'This tutor model is not available for the current key. Please check the model or key tier.',
  session_lost: 'Lost connection to your tutor. Please restart the call.',
  reconnect_exhausted: 'Could not reconnect to your tutor. Please restart the call.',
  // Kept for older backends; current servers send key_required instead.
  config_missing_key: 'The tutor service is not configured. Please contact support.',
  key_required: 'Add your Gemini API key in Settings to start a call.',
  key_unreadable: 'Your stored key could not be read. Please add it again in Settings.',
  invalid_key_format: 'That does not look like a Gemini API key. Paste the full key from Google AI Studio.',
  session_max_lifetime: 'Session time limit reached. Please start a new call.',
  internal: 'Something went wrong. Please restart the call.',
  auth_required: 'Please sign in to continue.',
  invalid_credentials: 'That email or password is incorrect.',
}

/** Resolve a server error code to user-safe copy. */
export function errorMessageFor(code?: string, fallback?: string): string {
  if (code && ERROR_MESSAGES[code]) return ERROR_MESSAGES[code]
  // Unknown code: prefer the server's sentence only if it is short and looks
  // like prose (no '=' or ':' signalling embedded metadata), else generic.
  const safe = typeof fallback === 'string' && fallback.length > 0 && fallback.length <= 140 &&
    !/[=:]/.test(fallback)
  return safe ? (fallback as string) : 'A server error occurred. Please restart the call.'
}

/** Normalize a welcome-view topic choice. Returns '' for surprise/empty. */
export function normalizeTopic(topic?: unknown): string {
  if (typeof topic !== 'string') return ''
  const trimmed = topic.trim()
  if (!trimmed) return ''
  if (trimmed.toLowerCase() === SURPRISE_TOPIC_LABEL.toLowerCase()) return ''
  // Guard against accidental event objects / overlong injection via query.
  return trimmed.length > 120 ? trimmed.slice(0, 120) : trimmed
}

export function greetingFor(character: string) {
  const name = (character || 'Maya').trim() || 'Maya'
  if (name.toLowerCase() === 'kai') return "Hi! I'm Maya. What would you like to talk about today?"
  return `Hi! I'm ${name}. What would you like to talk about today?`
}

function createLiveSession() {
  const status = ref<SessionStatus>('idle')
  const statusMessage = ref('')
  const errorMessage = ref('')
  // Specific, non-generic call outcomes. `callBlocked` holds user-facing copy
  // (empty when not blocked) and is shown as a notice, never the error card.
  // `loginRequired` drives the auth screen when the pre-flight sees a 401.
  const callBlocked = ref('')
  const loginRequired = ref(false)
  // A non-fatal call_time_limit was seen: the coming close is a normal end,
  // not a dropped connection to reconnect or surface as an error card.
  let timeLimitReached = false
  // Server announced an intentional shutdown (server_draining frame / 1001).
  let serverDraining = false
  const transcript = ref('')
  const targetLanguage = ref('English')
  const userLevel = ref('Intermediate')
  const accent = ref('en-US')
  const character = ref<string>('Maya')
  const voice = ref<string>('Aoede')
  // Topic chosen on the welcome view. '' = surprise / no preset (Gemini picks).
  const selectedTopic = ref('')
  // Hands-free on touch devices, push-to-talk on desktop (P3.13). Recomputed
  // per session: micMode is never persisted, so a stored 'text' value cannot
  // strand a returning user in typing mode.
  const micMode = ref<MicMode>(
    defaultMicMode({
      coarsePointer:
        typeof window !== 'undefined' && typeof window.matchMedia === 'function'
          ? window.matchMedia('(pointer: coarse)').matches
          : false,
      maxTouchPoints:
        typeof navigator !== 'undefined' && typeof navigator.maxTouchPoints === 'number'
          ? navigator.maxTouchPoints
          : 0,
      stored: readStoredMicMode(),
    })
  )
  // Gesture for push_to_talk only. Defaults to hold so existing users see no
  // behaviour change until they opt in via Settings.
  const talkTrigger = ref<TalkTrigger>(readStoredTalkTrigger())
  // Style suggestions (v2 enhancement) per-user toggle. Default OFF.
  const styleSuggestions = ref<boolean>(readStoredStyleSuggestions())
  const isTalking = ref(false) // For Push-to-Talk
  const noiseThreshold = ref(0.01) // Gate to filter background music/hum (tune: see console rms logs)
  const allowInterruption = ref(true) // Toggle: can user barge-in while Kai speaks?
  const isWaitingAi = ref(false) // Between user turn-end and Kai's first response
  let waitingAiTimer: ReturnType<typeof setTimeout> | null = null

  const clearWaitingAiTimer = () => {
    if (waitingAiTimer !== null) {
      clearTimeout(waitingAiTimer)
      waitingAiTimer = null
    }
  }

  // Settings dialog visibility. Lives in the shared store (single source of
  // truth) so every entry point (welcome row, footer gears) toggles the same
  // ref directly instead of re-emitting events up the component tree.
  const showSettings = ref(false)
  const toggleSettings = () => {
    showSettings.value = !showSettings.value
  }
  const closeSettings = () => {
    showSettings.value = false
  }

  // Turn-aware chat history (Task 1). Legacy `transcript` ref is kept in sync
  // as last-bubble text for compat with the old UI during migration.
  let nextMsgId = 1
  const greetingText = () => greetingFor(character.value)
  const messages = ref<ChatMsg[]>([])
  const currentTurnSuggestions = ref<TurnSuggestions | null>(null)

  const recorder = useAudioRecorder()
  const player = useAudioPlayer()

  // Persist the gesture, and a deliberate voice mode. 'text' is never stored
  // (writeStoredMicMode drops it), so a reload cannot trap a user in typing.
  watch(talkTrigger, (value) => writeStoredTalkTrigger(value))
  watch(micMode, (value) => writeStoredMicMode(value))
  watch(styleSuggestions, (value) => writeStoredStyleSuggestions(value))

  // ---- Tap-to-talk turn state -------------------------------------------
  // All timing decisions live in utils/tapTimers.ts (pure, unit-tested).
  const tapWarning = ref(false) // "Still there?" caption, cleared on voice
  const notice = ref('') // transient user-facing message (cancel / cap)
  let tapStartedAt = 0
  let tapLastVoiceAt = 0
  let tapOverKai = false
  let noticeTimer: ReturnType<typeof setTimeout> | null = null

  const clearNoticeTimer = () => {
    if (noticeTimer !== null) {
      clearTimeout(noticeTimer)
      noticeTimer = null
    }
  }

  // Short-lived message under the mic. Auto-clears so it never sticks.
  const showNotice = (message: string) => {
    notice.value = message
    clearNoticeTimer()
    noticeTimer = setTimeout(() => {
      noticeTimer = null
      notice.value = ''
    }, 4000)
  }

  const resetTapState = () => {
    tapStartedAt = 0
    tapLastVoiceAt = 0
    tapOverKai = false
    tapWarning.value = false
    clearNoticeTimer()
    notice.value = ''
  }

  // Message the cancel path should surface. Set by the caller, consumed once.
  let pendingCancelNotice = ''

  // Cancel a tap turn without ever becoming a turn Kai answers: no silence
  // frames, no turn_complete. If activityStart was already sent (manual VAD),
  // it is closed with turn_cancel and the reply is discarded, because Gemini
  // waits inside an activity forever otherwise. The isTalking watcher owns the
  // cleanup so there is exactly one cancel path (it is async, so the notice is
  // carried over, not lost).
  const finalizeTapCancel = () => {
    cancelOpenTurn('tap-cancel')
    isWaitingAi.value = false
    clearWaitingAiTimer()
    dropEmptyVoicePlaceholders()
    syncTranscript()
    resetInterruptState()
    const message = pendingCancelNotice
    pendingCancelNotice = ''
    resetTapState()
    if (message) showNotice(message)
    info('turn.cancelled', { mode: 'tap' })
  }

  const cancelTapTurn = (message?: string) => {
    if (message) pendingCancelNotice = message
    if (isTalking.value) {
      isTalking.value = false // watcher runs finalizeTapCancel
      return
    }
    finalizeTapCancel() // already stopped: clean up inline
  }

  // Lost microphone (unplug / revoked permission / dead track). Every path must
  // stop capture and return to idle: never leave the UI stuck in recording.
  const handleStreamEnded = () => {
    warn('session.mic_stream_ended')
    const hadTurn = isTalking.value
    isTalking.value = false
    if (hadTurn) {
      // Never fabricate a turn end for audio the backend never received.
      pendingCancelNotice = 'Microphone disconnected. Tap to try again'
      finalizeTapCancel()
    }
    // Safety net: the socket is still up, so an activity opened on press must
    // be closed or Gemini waits inside it forever. There is no usable audio,
    // so discard whatever it answers.
    cancelOpenTurn('mic-lost')
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    pttChunkCount = 0
    pttVoicedCount = 0
    droppedChunkCount = 0
    resetTapState()
    try {
      recorder.stopRecording()
    } catch {}
    showNotice('Microphone disconnected. Tap to try again')
  }

  // Why the next turn is ending, so the single send path can log/label it.
  // Set by tap auto-stop; cleared whenever a turn ends or starts.
  let pendingTurnEndReason = ''

  // Evaluate tap timing for this chunk. Returns true when the turn must end
  // now (the caller then clears isTalking and lets the watcher send/cancel).
  // Timers stay disarmed until the first voiced chunk (see tapTimers.ts).
  const tickTapTimers = (rms: number, now: number): boolean => {
    if (talkTrigger.value !== 'tap' || !isTalking.value) return false
    if (rms >= MIN_SPEECH_RMS) {
      // Speech resumed: reset the silence clock and drop the warning.
      tapLastVoiceAt = now
      tapWarning.value = false
    }
    const tick = evaluateTapTick({
      now,
      startedAt: tapStartedAt,
      lastVoiceAt: tapLastVoiceAt,
      overKai: tapOverKai,
    })
    switch (tick) {
      case 'warn':
        if (!tapWarning.value) {
          tapWarning.value = true
          debug('turn.tap_warning_shown', { silence_ms: 3000 })
        }
        return false
      case 'end-silence':
        pendingTurnEndReason = 'tap-silence'
        isTalking.value = false
        return true
      case 'end-max':
        pendingTurnEndReason = 'tap-max-duration'
        isTalking.value = false
        showNotice('Recording limit reached — sending what we got')
        return true
      case 'cancel-no-speech':
        cancelTapTurn("Didn't catch that. Tap to try again")
        return true
      case 'cancel-barge-silence':
        cancelTapTurn("Didn't catch that. Tap to try again")
        return true
      default:
        return false
    }
  }

  let ws: WebSocket | null = null
  // Browser <-> backend reconnect state. The provider side has its own resume;
  // this only covers the socket that actually drops (proxy idle, sleep, blip).
  let reconnectAttempts = 0
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null
  // True once endCall ran, so an intentional hangup never reconnects.
  let userEndedCall = true
  let pttChunkCount = 0
  let pttVoicedCount = 0
  let droppedChunkCount = 0
  // Manual-VAD bookkeeping. Auto-VAD is disabled server-side, so exactly one
  // activityStart must be open at a time and it must be closed with
  // activityEnd (the backend maps turn_start / turn_complete / turn_cancel).
  // This flag is the client's mirror of the backend's open activity: it lets
  // the next turn repair an activity whose end signal was lost (socket drop,
  // blur, mic loss, unmount) instead of leaving Gemini mid-activity forever.
  let activityOpen = false
  // Client-side turn id, incremented on each activityStart, so acceptance logs
  // can be lined up with the backend's turn=N lines.
  let turnSeq = 0
  let activitySinceAt = 0
  let lastTurnEndAt = 0
  // Server-minted correlation id, learned from the first status frame. Every
  // debug line carries it so a console screenshot can be joined to server logs
  // (DEBUGGING-STANDARDS TRC-2/TRC-4).
  let sessionId = ''

  // Manual-VAD debug diagnostics (NUXT_PUBLIC_DEBUG). Off by default; logs turn
  // ids, reasons and timings only — never audio content or transcript text.
  // Resolved once: the flag is build-time baked and never changes at runtime.
  let debugFlag: boolean | null = null
  const debugEnabled = (): boolean => {
    if (debugFlag !== null) return debugFlag
    try {
      const cfg = useRuntimeConfig()
      debugFlag = Boolean((cfg.public as Record<string, unknown>).debug)
    } catch {
      debugFlag = false
    }
    return debugFlag
  }

  const debugLog = (event: string, detail: string) => {
    if (!debugEnabled()) return
    // Delegate to the shared sink so gating, redaction and correlation are
    // centralised (LOG-19). `detail` is a projection, never a payload.
    debug(event, { detail })
  }

  const resetActivityClock = () => {
    activitySinceAt = 0
  }

  // Sweep timer for an empty voice placeholder (see armEmptyVoiceSweeper).
  let emptyVoiceTimer: ReturnType<typeof setTimeout> | null = null
  // Open-mic auto turn-end state (mirrors PTT release logic)
  let openSentCount = 0
  let openGatedCount = 0
  let openTurnActive = false
  let openVoiceStreak = 0
  let openLastVoiceAt = 0
  let openLastLogAt = 0
  const OPEN_MIC_STREAK_NEEDED = 2 // ~160ms sustained speech to open a turn
  // Barge-in debounce: require N consecutive loud chunks to trigger,
  // avoiding false triggers from speaker echo / transient noise.
  let interruptStreak = 0
  let interruptedThisTurn = false
  const INTERRUPT_MULT = 1.5
  const INTERRUPT_STREAK_NEEDED = 2 // ~160ms of loud voice

  // Last turn id whose turn_complete was handled. The provider can repeat
  // turnComplete for the same turn; a repeat must not re-finalize (and must
  // never duplicate bubbles). Turn ids are monotonic, so equality means
  // duplicate delivery.
  let lastTurnCompleteId: number | null = null

  // Max transcript chars kept for live subtitle (prevents unbounded growth).
  let lastSpeaker = ''

  const syncTranscript = () => {
    const last = messages.value[messages.value.length - 1]
    transcript.value = last ? last.text : ''
    lastSpeaker = last ? (last.role === 'user' ? 'user' : last.role === 'tutor' ? 'tutor' : '') : ''
  }

  const clearMessages = () => {
    messages.value = []
    syncTranscript()
  }

  const pushCapped = (msg: ChatMsg) => {
    messages.value.push(msg)
    // Cap: 100 bubbles max, drop oldest non-greeting (greeting pinned in idle).
    while (messages.value.length > MAX_BUBBLES) {
      const idx = messages.value.findIndex((m) => m.role !== 'system')
      if (idx === -1) break
      messages.value.splice(idx, 1)
    }
  }

  // An empty voice bubble is a live capture placeholder, not content: drop it
  // whenever a turn ends without a transcript, so no "Voice note" ghost bubble
  // is left in the stream.
  const dropEmptyVoicePlaceholders = () => {
    let popped = false
    while (messages.value.length > 0) {
      const lastMsg = messages.value[messages.value.length - 1]
      if (lastMsg && lastMsg.role === 'user' && lastMsg.isVoice && !lastMsg.text && !lastMsg.feedback && !lastMsg.correction) {
        messages.value.pop()
        popped = true
      } else {
        break
      }
    }
    if (popped) cancelEmptyVoiceSweeper()
  }

  // Self-heal for the silence case: an empty placeholder waits on the server
  // for its transcript, but a noise-only turn is never answered (no
  // transcript, no turn_complete), so it would pulse forever. Sweep it after
  // EMPTY_VOICE_TTL_MS. The timer is per placeholder: any successful capture
  // (bubble filled, popped, or id advanced) disarms it.
  const cancelEmptyVoiceSweeper = () => {
    if (emptyVoiceTimer !== null) {
      clearTimeout(emptyVoiceTimer)
      emptyVoiceTimer = null
    }
  }

  const armEmptyVoiceSweeper = (placeholderId: number) => {
    cancelEmptyVoiceSweeper()
    emptyVoiceTimer = setTimeout(() => {
      emptyVoiceTimer = null
      const last = messages.value[messages.value.length - 1]
      if (last && last.id === placeholderId && last.role === 'user' && last.isVoice && !last.text && !last.feedback && !last.correction) {
        messages.value.pop()
        syncTranscript()
      }
    }, EMPTY_VOICE_TTL_MS)
  }

  const ensureUserPlaceholder = () => {
    const last = messages.value[messages.value.length - 1]
    if (last && last.role === 'user' && last.isVoice && !last.text) {
      last.streaming = true
      return
    }
    const msg: ChatMsg = {
      id: nextMsgId++,
      role: 'user',
      text: '',
      streaming: true,
      isVoice: true,
      hidden: true,
      // Only bind when an activity is already open; otherwise sendTurnStart
      // stamps the bubble the moment the id is minted.
      turnId: activityOpen ? turnSeq : undefined,
    }
    pushCapped(msg)
    armEmptyVoiceSweeper(msg.id)
    syncTranscript()
  }

  // ---- Turn-bound correction delivery -----------------------------------
  // A correction is held until its turn's transcript is final, then attached
  // to that turn's bubble. Anything that arrives before the words have settled
  // is parked here instead of being painted against a partial sentence.
  const pendingFeedback = new Map<number, any>()
  const settleTimers = new Map<number, ReturnType<typeof setTimeout>>()
  const correctionWindows = new Map<number, ReturnType<typeof setTimeout>>()
  // Tracks turns whose tutor reply has completed (turn_complete received).
  // Under nonblocking speak-first mode, the tool call frequently lands 1.5–3s
  // after activityEnd (after TRANSCRIPT_SETTLE_MS), while the tutor is still
  // speaking. We must keep "Checking..." until either the tool frame arrives,
  // the tutor finishes the turn, or CORRECTION_WINDOW_MS expires.
  const tutorTurnDone = new Set<number>()
  // Turns for which the server kicked off an async recovery retry after
  // turn_complete omitted report_learning_feedback. Keeps "Checking…" open
  // (bounded by CORRECTION_WINDOW_MS) until recovery delivers a verdict.
  const awaitingRetryFeedback = new Set<number>()

  const clearTurnTimer = (map: Map<number, ReturnType<typeof setTimeout>>, turnId: number) => {
    const timer = map.get(turnId)
    if (timer !== undefined) {
      clearTimeout(timer)
      map.delete(turnId)
    }
  }

  const findTurnMessage = (turnId: number): ChatMsg | undefined => {
    for (let i = messages.value.length - 1; i >= 0; i--) {
      const m = messages.value[i]
      if (m && m.role === 'user' && m.turnId === turnId) return m
    }
    return undefined
  }

  // Most recent Kai bubble carrying this turn id. Answer text that arrives
  // after a finalize (turn_complete, interruption) reopens it instead of
  // splitting one answer across several unrelated bubbles. Only a new turn
  // id opens a new bubble.
  const findKaiMessage = (turnId: number): ChatMsg | undefined => {
    for (let i = messages.value.length - 1; i >= 0; i--) {
      const m = messages.value[i]
      if (m && m.role === 'tutor' && !m.hidden && m.turnId === turnId) return m
    }
    return undefined
  }

  // Fallback for servers that do not stamp turn ids: the newest user turn that
  // is still awaiting a verdict. Never a bubble that already has one.
  const newestPendingUserTurnId = (): number | null => {
    for (let i = messages.value.length - 1; i >= 0; i--) {
      const m = messages.value[i]
      if (m && m.role === 'user' && m.turnId !== undefined) {
        if (m.feedbackStatus === 'pending' || m.feedbackStatus === undefined) return m.turnId
      }
    }
    return null
  }

  // Bind a correction record onto its own turn. Re-delivery for the same turn
  // replaces the record rather than stacking a second bubble.
  const applyCorrectionToTurn = (turnId: number, record: TurnCorrection) => {
    const target = findTurnMessage(turnId)
    if (!target) {
      // The turn is gone (capped out or reset): nothing to annotate.
      debug('correction.turn_missing', { turn_id: turnId })
      return
    }
    target.turnCorrection = record
    target.analysis = {
      status: 'corrected',
      original: record.originalText,
      corrected_full: record.correctedText,
      errors: record.errorSpans,
    }
    target.correction = {
      original: record.errorSpans[0]?.span_original || record.originalText,
      replacement: record.errorSpans[0]?.span_corrected || record.correctedText,
      category: record.category,
    }
    target.feedback = record.shortExplanation
    target.feedbackStatus = 'corrected'
    target.transcriptFinal = true
    if (target.hidden) target.hidden = false
    cancelEmptyVoiceSweeper()
  }

  const applyGoodToTurn = (turnId: number) => {
    const target = findTurnMessage(turnId)
    if (!target) return
    target.feedbackStatus = 'good'
    target.transcriptFinal = true
    delete target.correction
    delete target.turnCorrection
    delete target.feedback
    delete target.analysis
  }

  // applyUnavailableToTurn resolves a turn for which no verdict exists.
  //
  // It is the honest counterpart to applyGoodToTurn: both clear the spinner,
  // but only this one avoids asserting that the sentence was correct. Reached
  // when the feedback step produced nothing — no tool call, an empty payload,
  // or nothing inside the correction window — which the eval harness now
  // counts as a reliability event rather than a detection miss.
  const applyUnavailableToTurn = (turnId: number, reason: string) => {
    const target = findTurnMessage(turnId)
    if (!target) return
    target.feedbackStatus = 'unavailable'
    target.transcriptFinal = true
    delete target.correction
    delete target.turnCorrection
    delete target.feedback
    delete target.analysis
    // Counts only, never text (LOG-19). This is the production signal for how
    // often the pipeline drops a verdict.
    info('feedback.unavailable', { turn_id: turnId, reason })
  }

  const resolveFeedback = (turnId: number, payload: any) => {
    awaitingRetryFeedback.delete(turnId)
    const target = findTurnMessage(turnId)
    if (payload && payload.status === 'unavailable') {
      if (target) {
        if (isMetaUtterance(target.text)) {
          target.feedbackStatus = 'not_applicable'
          target.transcriptFinal = true
          delete target.correction
          delete target.turnCorrection
          delete target.feedback
          delete target.analysis
        } else {
          applyUnavailableToTurn(turnId, 'retry_failed')
        }
      }
      clearTurnTimer(correctionWindows, turnId)
      return
    }
    // Enhancement (v2) is parsed before the correction verdict: it must attach
    // even when the sentence is correct, which is precisely the case the v1
    // "good" path would otherwise erase.
    //
    // On a split-delivery server (v2 two-event), the correction frame carries
    // no enhancement; a pending flag is set so the panel can show a
    // placeholder while the second frame is in flight. A monolithic server
    // (older v2, or v1) puts everything in one payload and never sets it.
    const enhancement = parseEnhancement(payload)
    if (target) {
      if (enhancement) {
        target.enhancement = enhancement
        target.enhancementPending = false
      } else if (payload && payload.enhancement_pending === true) {
        target.enhancementPending = true
      }
    }
    const analysis = parseAndValidateAnalysis(payload, target?.text || '')
    if (!analysis) {
      warn('analysis.invalid_payload', { turn_id: turnId })
      // Invalid / contradictory payload must not leave the bubble spinning,
      // and must not claim the sentence was correct: we have no verdict.
      if (target && target.feedbackStatus === 'pending') {
        if (isMetaUtterance(target.text)) {
          target.feedbackStatus = 'not_applicable'
          target.transcriptFinal = true
          delete target.correction
          delete target.turnCorrection
          delete target.feedback
          delete target.analysis
        } else {
          applyUnavailableToTurn(turnId, 'invalid_payload')
        }
      }
      clearTurnTimer(correctionWindows, turnId)
      return
    }
    if (analysis.status === 'not_applicable') {
      const msg = findTurnMessage(turnId)
      if (msg) {
        msg.feedbackStatus = 'not_applicable'
        msg.transcriptFinal = true
        delete msg.correction
        delete msg.turnCorrection
        delete msg.feedback
        delete msg.analysis
      }
      clearTurnTimer(correctionWindows, turnId)
      return
    }
    if (analysis.status === 'correct') {
      applyGoodToTurn(turnId)
      clearTurnTimer(correctionWindows, turnId)
      return
    }
    // Decide against the sentence the learner will actually see. A correction
    // that no longer matches the final transcript is dropped, never painted.
    const decision = decideCorrection({
      analysis,
      finalText: target?.text || '',
      isFinal: target?.transcriptFinal === true,
    })
    if (decision.action === 'hold') {
      // Still settling: park it and let the settle path retry. Re-arm in case
      // the settle timer already fired for an earlier piece of this turn.
      pendingFeedback.set(turnId, payload)
      armTranscriptSettle(turnId)
      return
    }
    if (decision.action === 'drop') {
      // Lightweight, production-visible: a dropped correction is a silent
      // user-facing outcome ("no correction appeared"), so its reason must be
      // diagnosable without turning on debug logging. Counts only, never text.
      // Lengths only, and computed before the call so the log line itself
      // carries no payload identifier (LOG-19).
      const inputLen = (target?.text || '').length
      info('correction.dropped', {
        turn_id: turnId,
        reason: decision.reason,
        model_spans: analysis.errors.length,
        input_len: inputLen,
      })
      // A correction we cannot place must not leave the bubble spinning, but
      // it must not claim the sentence was correct either: the model reported
      // an error and we failed to anchor it, so we genuinely do not know.
      // Empty transcripts stay hidden; they must not earn any chip at all.
      if (decision.reason !== 'empty-transcript') {
        applyUnavailableToTurn(turnId, 'correction_dropped:' + decision.reason)
      }
      clearTurnTimer(correctionWindows, turnId)
      return
    }
    clearTurnTimer(correctionWindows, turnId)
    applyCorrectionToTurn(
      turnId,
      createTurnCorrection({ turnId, analysis: decision.analysis })
    )
    // A re-anchor means the model's sentence did not match the final
    // transcript, so the correction was rebuilt from the learner's own words.
    // Worth recording: it is the signal that ASR and the model disagreed.
    if (decision.reason === 'reanchored') {
      const modelLen = analysis.original.length
      const finalLen = (target?.text || '').length
      info('correction.reanchored', {
        turn_id: turnId,
        reason: decision.reason,
        spans: decision.analysis.errors.length,
        model_len: modelLen,
        final_len: finalLen,
      })
    } else {
      debug('correction.applied', { turn_id: turnId, reason: decision.reason })
    }
  }

  // Resolve a turn that has no verdict to report. Never leaves a spinner
  // behind, and never invents success: silence means we do not know, not that
  // the sentence was correct (the old "Looks good" fallback was a false
  // reassurance the eval flagged).
  const resolveMissingVerdict = (turnId: number) => {
    const msg = findTurnMessage(turnId)
    if (!msg || msg.feedbackStatus !== 'pending') return
    msg.transcriptFinal = true
    if (isMetaUtterance(msg.text)) {
      msg.feedbackStatus = 'not_applicable'
      delete msg.correction
      delete msg.turnCorrection
      delete msg.feedback
      delete msg.analysis
      return
    }
    applyUnavailableToTurn(turnId, 'no_feedback_in_window')
  }

  // The transcript has stopped moving: apply anything parked for this turn and
  // close the "Checking…" window.
  const markTranscriptFinal = (turnId: number) => {
    clearTurnTimer(settleTimers, turnId)
    const msg = findTurnMessage(turnId)
    if (!msg) {
      clearTurnTimer(correctionWindows, turnId)
      pendingFeedback.delete(turnId)
      return
    }
    // Typed input is final on send: the quiet period says nothing about its
    // verdict, so keep the bounded checking window armed instead of closing
    // it here. Otherwise the turn waits forever for a frame that never comes.
    if (msg.transcriptFinal) return
    msg.transcriptFinal = true
    const parked = pendingFeedback.get(turnId)
    if (parked !== undefined) {
      clearTurnTimer(correctionWindows, turnId)
      pendingFeedback.delete(turnId)
      resolveFeedback(turnId, parked)
      // Parked feedback can itself be held again (a stray word landed while it
      // was being resolved). Re-arm so the turn cannot stay "Checking…".
      if (findTurnMessage(turnId)?.feedbackStatus === 'pending') armTranscriptSettle(turnId)
      return
    }
    // Only mark unavailable at settle time if the tutor has already finished
    // replying for this turn and no server retry is in flight; otherwise keep
    // the checking window armed so late / retried verdicts never flash
    // "Feedback unavailable" first.
    if (tutorTurnDone.has(turnId) && !awaitingRetryFeedback.has(turnId)) {
      clearTurnTimer(correctionWindows, turnId)
      resolveMissingVerdict(turnId)
    }
  }

  // Arm the settle timer: the turn's transcript is final once no new words
  // arrive for TRANSCRIPT_SETTLE_MS. Also arm the bounded checking window so a
  // lost tool call cannot leave "Checking…" forever.
  const armTranscriptSettle = (turnId: number) => {
    clearTurnTimer(settleTimers, turnId)
    settleTimers.set(
      turnId,
      setTimeout(() => {
        settleTimers.delete(turnId)
        markTranscriptFinal(turnId)
      }, TRANSCRIPT_SETTLE_MS)
    )
    // Reset the checking window from the latest user transcript/turn-end event
    // so long utterances never burn through the 20s tool-call budget while the
    // learner is still speaking.
    clearTurnTimer(correctionWindows, turnId)
    correctionWindows.set(
      turnId,
      setTimeout(() => {
        correctionWindows.delete(turnId)
        resolveMissingVerdict(turnId)
      }, CORRECTION_WINDOW_MS)
    )
  }

  const clearAllTurnTimers = () => {
    for (const t of settleTimers.values()) clearTimeout(t)
    for (const t of correctionWindows.values()) clearTimeout(t)
    settleTimers.clear()
    correctionWindows.clear()
    pendingFeedback.clear()
    tutorTurnDone.clear()
    awaitingRetryFeedback.clear()
  }

  const finalizeUserVoiceTurn = () => {
    const last = messages.value[messages.value.length - 1]
    // A placeholder with no text yet must stay streaming: it is the slot the
    // late user transcript appends into. Finalizing it early orphans a
    // contentless "Voice note" bubble and pushes the transcript into a second
    // one. Empty ones are dropped by turn_complete / Kai's reply instead.
    if (last && last.role === 'user' && last.text) {
      last.streaming = false
      if (!last.feedbackStatus) last.feedbackStatus = 'pending'
      // Words can still stream in after activityEnd, so the turn only becomes
      // "final" after a quiet period, not at the release edge.
      armTranscriptSettle(last.turnId ?? turnSeq)
    }
    syncTranscript()
  }

  // Collapse repeated full sentences (>= 3 words) inside a single tutor bubble
  // when the model repeats its spoken turn verbatim after a tool response.
  const dedupeRepeatedTutorSentences = (raw: string): string => {
    const parts = raw.split(/(?<=[.!?])\s+/)
    if (parts.length <= 1) return raw
    const seen = new Set<string>()
    const kept: string[] = []
    for (let i = 0; i < parts.length; i++) {
      const part = parts[i]
      if (!part) continue
      const norm = part.toLowerCase().replace(/[^a-z0-9\s]/g, '').replace(/\s+/g, ' ').trim()
      const wordCount = norm ? norm.split(' ').length : 0
      const isComplete = /[.!?]$/.test(part.trim())
      if (isComplete && wordCount >= 3) {
        if (seen.has(norm)) continue
        seen.add(norm)
      } else if (!isComplete && norm.length >= 25) {
        // Hide a trailing partial repeat while it is still streaming.
        let isPrefixRepeat = false
        for (const prev of seen) {
          if (prev.startsWith(norm)) {
            isPrefixRepeat = true
            break
          }
        }
        if (isPrefixRepeat) continue
      }
      kept.push(part)
    }
    return kept.join(' ')
  }

  // §7.7 reducer: incremental space-concat per bubble, speaker-change split,
  // same-speaker append, new bubble after finalize. Seamlessly updates voice bubble
  // with speech-to-text text when available.
  const appendChatMessage = (speaker: string, text: string, turnId?: number) => {
    if (!text) return
    const role: 'tutor' | 'user' = speaker === 'user' ? 'user' : 'tutor'

    // When tutor responds, remove any untranscribed user voice note bubble.
    // A reply is not a verdict: if no feedback arrived for the turn, resolve
    // it as unavailable rather than inferring that the sentence was correct.
    if (role === 'tutor') {
      dropEmptyVoicePlaceholders()
      for (const m of messages.value) {
        if (m.role === 'user' && !m.streaming && !m.correction && m.feedbackStatus === 'pending') {
          if (isMetaUtterance(m.text)) {
            m.feedbackStatus = 'not_applicable'
            delete m.turnCorrection
            delete m.feedback
            delete m.analysis
          } else if (m.turnId !== undefined) {
            if (tutorTurnDone.has(m.turnId) && !awaitingRetryFeedback.has(m.turnId) && !correctionWindows.has(m.turnId)) {
              applyUnavailableToTurn(m.turnId, 'kai_replied_without_feedback')
            } else if (!correctionWindows.has(m.turnId)) {
              armTranscriptSettle(m.turnId)
            }
          } else {
            m.turnId = turnSeq
            armTranscriptSettle(m.turnId)
          }
        }
      }
    }

    // A turn-scoped transcript belongs to the bubble that carries its turnId.
    // Appending by position is what let late words from an older turn leak into
    // a newer bubble (and split one sentence across two).
    if (role === 'user' && turnId !== undefined) {
      const owner = findTurnMessage(turnId)
      if (owner) {
        // This turn's bubble is the only place its words may go, whether or
        // not it is still streaming: falling through to the positional append
        // is what let an older turn's tail land in a newer bubble.
        const sep = owner.text && !owner.text.endsWith(' ') ? ' ' : ''
        let combined = owner.text + sep + text
        if (combined.length > MAX_BUBBLE_CHARS) combined = combined.slice(0, MAX_BUBBLE_CHARS)
        owner.text = combined
        delete owner.hidden
        if (!owner.feedbackStatus) owner.feedbackStatus = 'pending'
        cancelEmptyVoiceSweeper()
        // New words mean the transcript is still moving: the turn is not final
        // yet, and a correction parked for it must wait for the settle clock.
        owner.transcriptFinal = false
        armTranscriptSettle(turnId)
        syncTranscript()
        return
      }
      // No bubble carries this turn id yet, so the words open a new bubble.
      // Never fall through to the positional append: that path would merge a
      // new turn into the previous bubble and produce one run-on sentence.
      const prev = messages.value[messages.value.length - 1]
      if (prev && prev.streaming) prev.streaming = false
      const init = text.length > MAX_BUBBLE_CHARS ? text.slice(0, MAX_BUBBLE_CHARS) : text
      pushCapped({
        id: nextMsgId++,
        role,
        text: init,
        streaming: true,
        turnId,
        feedbackStatus: 'pending',
      })
      armTranscriptSettle(turnId)
      syncTranscript()
      return
    }

    // A Kai answer belongs to the turn it was generated for. When more text
    // for the same turn arrives after a finalize (a late generation wave
    // past turn_complete, or a restart after an interruption), it appends
    // to the existing bubble — reopening it — instead of opening a new,
    // unrelated bubble. Without a turn id (older server) the positional
    // rule below applies as before.
    if (role === 'tutor' && turnId !== undefined) {
      const owner = findKaiMessage(turnId)
      if (owner) {
        const incoming = (text || '').trim()
        const current = (owner.text || '').trim()
        // Backend already dedups modelTurn.text vs outputTranscription, but
        // an identical repeat can still arrive (retry / resumed session /
        // model repetition). Skip exact dupes and repeated full sentences.
        if (incoming && (incoming === current || current.endsWith(incoming))) {
          if (!owner.streaming) owner.streaming = true
          syncTranscript()
          return
        }
        const sep = owner.text && !owner.text.endsWith(' ') ? ' ' : ''
        let combined = dedupeRepeatedTutorSentences(owner.text + sep + text)
        if (combined.length > MAX_BUBBLE_CHARS) combined = combined.slice(0, MAX_BUBBLE_CHARS)
        if (!owner.streaming) {
          // Reopening a finalized bubble: a later turn_complete for this
          // turn is a real finalize, not a duplicate delivery.
          lastTurnCompleteId = null
        }
        owner.text = combined
        owner.streaming = true
        syncTranscript()
        return
      }
    }

    const last = messages.value[messages.value.length - 1]
    if (last && last.role === role && (last.streaming || role === 'user')) {
      if (last.text === '') {
        last.text = text.length > MAX_BUBBLE_CHARS ? text.slice(0, MAX_BUBBLE_CHARS) : text
        // First transcript word: this capture is real, so it may paint.
        delete last.hidden
        if (role === 'user' && !last.feedbackStatus) last.feedbackStatus = 'pending'
        // An empty user placeholder just got its transcript: no sweep needed.
        if (role === 'user') cancelEmptyVoiceSweeper()
      } else {
        if (role === 'tutor') {
          const incomingKai = (text || '').trim()
          const currentKai = (last.text || '').trim()
          if (incomingKai && (incomingKai === currentKai || currentKai.endsWith(incomingKai))) {
            syncTranscript()
            return
          }
        }
        const sep = last.text && !last.text.endsWith(' ') ? ' ' : ''
        let combined = last.text + sep + text
        if (role === 'tutor') {
          combined = dedupeRepeatedTutorSentences(combined)
        }
        if (combined.length > MAX_BUBBLE_CHARS) combined = combined.slice(0, MAX_BUBBLE_CHARS)
        last.text = combined
      }
      if (role === 'user') {
        if (turnId !== undefined && last.turnId === undefined) last.turnId = turnId
        armTranscriptSettle(last.turnId ?? turnSeq)
      }
    } else {
      if (last && last.streaming) last.streaming = false
      const init = text.length > MAX_BUBBLE_CHARS ? text.slice(0, MAX_BUBBLE_CHARS) : text
      pushCapped({
        id: nextMsgId++,
        role,
        text: init,
        streaming: true,
        turnId: turnId ?? (role === 'user' ? turnSeq : undefined),
        feedbackStatus: role === 'user' ? 'pending' : undefined,
      })
      if (role === 'user') armTranscriptSettle(turnId ?? turnSeq)
    }
    syncTranscript()
  }

  // Kept for compat with pre-chat callers; now delegates to the messages reducer.
  const appendTranscript = (speaker: string, text: string) => {
    appendChatMessage(speaker, text)
  }
  const resetTranscript = () => {
    transcript.value = ''
    lastSpeaker = ''
  }

  // `turn_complete` finalizes every streaming bubble.
  const finalizeAllStreaming = () => {
    for (const m of messages.value) m.streaming = false
    syncTranscript()
  }

  // `interrupted` finalizes the cut-off Kai bubble in place (appends …) and
  // marks it interrupted. It never opens a bubble by itself: a restart
  // afterwards continues this same bubble (see the kai turnId rule above).
  const finalizeInterruptedKai = () => {
    for (const m of messages.value) {
      if (m.role === 'tutor' && m.streaming) {
        m.streaming = false
        m.interrupted = true
        if (m.text && !m.text.endsWith('…') && !m.text.endsWith('...')) m.text += '…'
      }
    }
    syncTranscript()
  }

  // Focus overlay mirrors the last streaming bubble that is actually
  // visible (hidden in-flight captures must never surface an empty line).
  const visibleMsgs = computed(() => messages.value.filter((m) => !m.hidden))
  const focusMsg = computed(() => [...visibleMsgs.value].reverse().find((m) => m.streaming) ?? null)
  const focusSpeaker = computed(() =>
    !focusMsg.value ? '' : focusMsg.value.role === 'user' ? 'You' : focusMsg.value.role === 'tutor' ? (character.value || 'Tutor') : 'System'
  )
  const focusText = computed(() => (focusMsg.value ? focusMsg.value.text : ''))

  // Manual-VAD turn start. turn_start is forwarded by the backend as Gemini's
  // activityStart, which is what defines a turn when auto-VAD is disabled.
  // Idempotent: a duplicate press must not open a second activity.
  const sendTurnStart = (reason: string) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return false
    if (activityOpen) {
      debug('turn.start_ignored', { reason, already_open: true })
      debugLog('activityStart.ignored', `reason=${reason} already-open=${Date.now() - activitySinceAt}ms`)
      return false
    }
    // Allocate the id first: the frame must carry the same number the client
    // logs, so both sides agree on turn identity (DEBUGGING-STANDARDS TRC-3).
    turnSeq++
    setTurn(turnSeq)
    lastTurnCompleteId = null
    // Stamp the open capture with the turn that is actually starting. The
    // bubble may have been created before activityStart (first voiced chunk),
    // so this is where a user turn gets its identity.
    const openCapture = messages.value[messages.value.length - 1]
    if (openCapture && openCapture.role === 'user' && openCapture.streaming && openCapture.turnId === undefined) {
      openCapture.turnId = turnSeq
    }
    ws.send(JSON.stringify({ type: 'turn_start', turn_id: turnSeq }))
    dispatchPhase('user_speech')
    activityOpen = true
    activitySinceAt = Date.now()
    debug('turn.start', { reason })
    debugLog('activityStart', `reason=${reason} t=${new Date(activitySinceAt).toISOString()}`)
    return true
  }

  // Open the activity on the first chunk that is actually forwarded, when the
  // press edge deliberately did not (Interrupt OFF while Kai speaks) or when
  // the mode has no press edge at all (open mic). Safe to call per chunk: it
  // only writes once per turn. The user bubble is still opened by the normal
  // voiced-chunk path, so this never paints an empty turn.
  const ensureTurnStarted = (reason: string) => {
    if (activityOpen) return
    sendTurnStart(reason)
  }

  // Abort a turn whose activityStart was already sent but which captured no
  // sustained speech. Sends turn_cancel (backend -> activityEnd) and asks the
  // backend to drop the reply to that empty turn, so no bubble and no audio
  // come back. Never sends trailing silence: this is a cancel, not a turn.
  const cancelOpenTurn = (reason: string) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      activityOpen = false
      resetActivityClock()
      return
    }
    if (!activityOpen) return
    const held = activitySinceAt ? Date.now() - activitySinceAt : 0
    ws.send(JSON.stringify({ type: 'turn_cancel', turn_id: turnSeq }))
    activityOpen = false
    resetActivityClock()
    info('turn.cancel', { reason })
    debugLog('turn_cancel', `reason=${reason} held=${held}ms`)
  }

  // Shared turn-end: trailing silence + turn_complete. The backend maps
  // turn_complete to Gemini's activityEnd (manual VAD; auto-VAD is disabled,
  // so audioStreamEnd is never sent). Must allocate a fresh buffer per send —
  // reusing the same ArrayBuffer across ws.send() is unreliable.
  const sendTurnEnd = (reason: string) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return
    finalizeUserVoiceTurn()
    lastTurnCompleteId = null
    // 3 separate 80ms silence chunks (1280 Int16 samples each).
    for (let i = 0; i < 3; i++) {
      ws.send(new Int16Array(1280).buffer as ArrayBuffer)
    }
    ws.send(JSON.stringify({ type: 'turn_complete', turn_id: turnSeq }))
    dispatchPhase('user_done')
    activityOpen = false
    const held = activitySinceAt ? Date.now() - activitySinceAt : 0
    resetActivityClock()
    lastTurnEndAt = Date.now()
    debug('turn.end', { reason })
    debugLog('activityEnd', `reason=${reason} held=${held}ms t=${new Date(lastTurnEndAt).toISOString()}`)
    resetInterruptState()
    // Tap bookkeeping must not survive the turn that just ended.
    tapStartedAt = 0
    tapLastVoiceAt = 0
    tapOverKai = false
    tapWarning.value = false
    isWaitingAi.value = true
    clearWaitingAiTimer()
    waitingAiTimer = setTimeout(() => {
      if (isWaitingAi.value) {
        debug('turn.ai_timeout', { timeout_ms: 6000 })
        isWaitingAi.value = false
        clearWaitingAiTimer()
      }
    }, 6000)
  }

  // Returns true if this chunk should be treated as a barge-in.
  // On first trigger it stops local playback immediately for
  // zero-latency feel (backend + Gemini `interrupted` event follows).
  // Streak is required on every trigger to avoid transient-noise storms.
  const tryBargeIn = (rms: number, thresh: number, source: string): boolean => {
    if (micMode.value === 'text') return false
    if (!player.isPlaying.value) {
      interruptStreak = 0
      return false
    }
    if (!allowInterruption.value) return false
    if (rms < thresh * INTERRUPT_MULT) {
      interruptStreak = 0
      return false
    }
    interruptStreak++
    if (interruptStreak < INTERRUPT_STREAK_NEEDED) {
      return false // wait for confirmation chunk
    }
    if (!interruptedThisTurn) {
      interruptedThisTurn = true
      debug('turn.barge_in', { source, rms: Number(rms.toFixed(4)) })
      player.stopAll()
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'interrupt', data: { source } }))
      }
    }
    return true
  }

  const resetInterruptState = () => {
    interruptStreak = 0
    interruptedThisTurn = false
  }

  // Watch isTalking for Push-to-Talk press/release
  watch(isTalking, (newVal, oldVal) => {
    // §7.6 text gating: force isTalking false, never send turn_start/end.
    if (micMode.value === 'text') {
      if (newVal) isTalking.value = false
      return
    }
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      // Socket died mid-turn: never leave the UI stuck in recording.
      if (oldVal && !newVal) resetTapState()
      return
    }
    if (!oldVal && newVal) {
      isWaitingAi.value = false
      clearWaitingAiTimer()
      // Guard: stale Text→PTT switches must not fire a turn_start.
      if (micMode.value !== 'push_to_talk') return
      // PTT pressed — open the turn on the server (manual VAD: activityStart).
      // No user bubble yet: a press that carries no voice must stay invisible.
      debug('ptt.pressed')
      // Tap bookkeeping: timers stay disarmed until the first voiced chunk.
      tapStartedAt = Date.now()
      tapLastVoiceAt = 0
      tapOverKai = player.isPlaying.value
      tapWarning.value = false
      pendingTurnEndReason = ''
      currentTurnSuggestions.value = null
      pttChunkCount = 0
      pttVoicedCount = 0
      droppedChunkCount = 0
      // Barge-in. activityStart is what tells Gemini the user took the turn in
      // manual-VAD mode, so with Interrupt ON a press over Kai opens it and the
      // server cuts its generation; local playback still stops on the debounced
      // chunk gate / `interrupted` event, exactly as before (stopping it here
      // would bypass that debounce and let a stray press kill Kai's audio).
      //
      // Interrupt OFF + Kai speaking: do NOT open an activity. Every mic chunk
      // is gated until Kai stops, and an activityStart during generation would
      // interrupt Kai server-side even though the user disabled that. The first
      // forwarded chunk lazily opens the turn instead (ensureTurnStarted).
      if (tapOverKai && !allowInterruption.value) {
        debug('ptt.deferred', { reason: 'interrupt_off' })
      } else {
        sendTurnStart('ptt-press')
        if (tapOverKai) {
          // A press over Kai's audio is a deliberate barge-in, not echo:
          // flag it like the RMS gate does so the backend's
          // suspected-false-barge-in counter does not misread it.
          // (tapOverKai here implies Interrupt ON; OFF defers above.)
          if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({ type: 'interrupt', data: { source: 'ptt-press' } }))
          }
        }
      }
    }
    if (oldVal && !newVal) {
      // Guard: ignore mode-switch releases. A hold that never carried voice is
      // cancelled outright, so silence never becomes a turn Kai has to answer.
      if (micMode.value !== 'push_to_talk') return
      // Tap auto-stop reasons (silence / max duration) arrive via the tick.
      const reason = pendingTurnEndReason || 'ptt-release'
      pendingTurnEndReason = ''
      if (pttVoicedCount < MIN_PTT_VOICED_CHUNKS) {
        debug('ptt.released_no_voice', { chunks: pttChunkCount, voiced: pttVoicedCount, dropped: droppedChunkCount })
        // The activity may already be open on Gemini (activityStart on press).
        // Close it, but tell the backend to discard the reply: an empty turn
        // must not produce a bubble, audio, or a "thinking" state.
        cancelOpenTurn('short-press')
        isWaitingAi.value = false
        clearWaitingAiTimer()
        dropEmptyVoicePlaceholders()
        syncTranscript()
        resetInterruptState()
        // Tap mode gets a light message; hold mode stays silent as before.
        const message =
          pendingCancelNotice ||
          (talkTrigger.value === 'tap' ? "Didn't catch that. Tap to try again" : '')
        pendingCancelNotice = ''
        resetTapState()
        if (message) showNotice(message)
        return
      }
      debug('ptt.released', { chunks: pttChunkCount, voiced: pttVoicedCount, dropped: droppedChunkCount })
      tapWarning.value = false
      sendTurnEnd(reason)
    }
  })

  // Reset open-mic turn state when switching modes mid-call.
  // If an open-mic turn was active, end it explicitly so Gemini does not wait
  // forever for activityEnd (manual VAD: there is no audioStreamEnd fallback).
  watch(micMode, (newVal) => {
    if (openTurnActive && ws && ws.readyState === WebSocket.OPEN) {
      debug('mic.mode_switched_mid_turn')
      sendTurnEnd(newVal === 'text' ? 'mode-switch-to-text' : 'mode-switch')
    } else if (!openTurnActive) {
      // Open-mic turn bookkeeping is off, but a PTT press may have opened the
      // activity; the watcher above already sent on a voiced release, so only
      // an aborted press can still be open here.
      cancelOpenTurn('mode-switch')
    }
    // Force-talk off so a held PTT button cannot fire a stale release turn.
    isTalking.value = false
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    resetInterruptState()
    info('mic.mode_changed', { mode: micMode.value })
  })

  // Switching Hold<->Tap mid-capture must end the turn cleanly, exactly like a
  // mode switch: the new gesture must not inherit an open microphone.
  watch(talkTrigger, (next, prev) => {
    if (next === prev) return
    if (isTalking.value) {
      // Drop isTalking and let the isTalking watcher send (if voice was
      // captured) or cancel — switching gesture must never discard speech.
      debug('mic.trigger_changed', { trigger: next })
      isTalking.value = false
    } else {
      resetTapState()
    }
  })

  // Explicit conversation phase (P3.12). Every Gemini Live event that changes
  // what the user should see is fed through one machine, so the header can
  // never show a stale "Ready" or flash Listening during a reconnect.
  const phase = ref<SessionPhase>('idle')
  const dispatchPhase = (event: PhaseEvent) => {
    const next = nextPhase(phase.value, event)
    if (next !== phase.value) {
      debug('phase.transition', { from: phase.value, to: next, event })
      phase.value = next
    }
  }
  const phaseLabelText = computed(() => phaseLabel(phase.value, character.value))
  const phaseDotClass = computed(() => phaseDot(phase.value))

  // Server turn state stays true across inter-chunk network gaps so the
  // UI does not flicker speaking -> listening mid-response.
  // Declared as reactive ref so computed status and conversationState recompute reliably.
  const aiTurnActive = ref(false)
  let aiGapTimer: ReturnType<typeof setTimeout> | null = null
  let expectingMoreChunks = false

  // Watch player.isPlaying to handle playout queue drain smoothly
  watch(player.isPlaying, (playing) => {
    if (!playing) {
      if (!expectingMoreChunks) {
        // Playout drained and turn_complete already arrived: Kai is done speaking now.
        if (aiGapTimer) {
          clearTimeout(aiGapTimer)
          aiGapTimer = null
        }
        aiTurnActive.value = false
        dispatchPhase('tutor_done')
      } else {
        // Playout drained but server hasn't sent turn_complete yet:
        // Hold aiTurnActive for a brief gap window (400ms) to bridge network jitter.
        // If no new audio chunk arrives within 400ms, clear aiTurnActive.
        if (aiGapTimer) clearTimeout(aiGapTimer)
        aiGapTimer = setTimeout(() => {
          aiGapTimer = null
          expectingMoreChunks = false
          aiTurnActive.value = false
        }, 400)
      }
    } else {
      // Audio is actively playing through speakers
      if (aiGapTimer) {
        clearTimeout(aiGapTimer)
        aiGapTimer = null
      }
    }
  })

  const resolveWsUrl = (params: URLSearchParams): string => {
    const cfg = useRuntimeConfig()
    const configured = ((cfg.public as Record<string, unknown>).wsUrl as string | undefined)?.trim()
    if (configured) return `${configured}?${params.toString()}`
    // Deploy safety: NUXT_PUBLIC_WS_URL is baked at build time. Empty value in
    // production means split frontend/backend will silently hit the wrong host.
    try {
      if (typeof import.meta !== 'undefined' && import.meta.env?.PROD) {
        warn('config.ws_url_missing', {
          consequence: 'falling back to same-origin or localhost:8080',
        })
      }
    } catch {}
    // Any loopback spelling (localhost, 127.0.0.1, [::1], 0.0.0.0) means local
    // `make dev`: always talk to the Go backend directly. Same-origin
    // /ws/live is only for split deploys / explicit NUXT_PUBLIC_WS_URL.
    // (Opening the dev page via 127.0.0.1/[::1] used to hit Nuxt itself and
    // fail the WS handshake with HTTP 200.)
    const hostname = typeof window !== 'undefined' && window.location?.hostname
      ? window.location.hostname.toLowerCase().replace(/^\[|\]$/g, '')
      : ''
    const isLoopback =
      hostname === '' ||
      hostname === 'localhost' ||
      hostname.endsWith('.localhost') ||
      hostname === '127.0.0.1' ||
      hostname === '::1' ||
      hostname === '0.0.0.0' ||
      hostname === '::'
    if (typeof window !== 'undefined' && window.location?.host && !isLoopback) {
      const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
      return `${proto}://${window.location.host}/ws/live?${params.toString()}`
    }
    return `ws://localhost:8080/ws/live?${params.toString()}`
  }

  // Computed state to show whether AI is currently speaking or listening.
  // aiTurnActive bridges inter-chunk gaps where the playout queue briefly drains.
  // 'reconnecting' is a real UI state (not derived speaking/listening) so the
  // orb/timer do not flicker back to idle mid-resume.
  const currentStatus = computed(() => {
    if (status.value === 'idle' || status.value === 'connecting' || status.value === 'reconnecting' || status.value === 'error') {
      return status.value
    }
    if (player.isPlaying.value || aiTurnActive.value) return 'speaking'
    if (isWaitingAi.value) return 'thinking'
    return 'listening'
  })

  const conversationState = computed<ConversationState>(() => {
    if (status.value === 'idle') return 'idle'
    if (status.value === 'error') return 'error'
    if (status.value === 'connecting') return 'connecting'
    if (status.value === 'reconnecting') return 'reconnecting'
    if (recorder.isMuted.value) return 'muted'
    if (player.isPlaying.value || aiTurnActive.value) return 'ai_speaking'
    if (isWaitingAi.value) return 'thinking'
    return 'listening'
  })

  // Usage pre-flight. The backend is the authority on quota, but a blocked
  // call must never open the mic or the socket: those burn quota and produce a
  // generic WS error a browser cannot read on upgrade. A transport failure
  // fails open — the WS gate still refuses — because a stale/failed usage
  // probe must not strand a user who actually has budget.
  const fetchUsage = async (): Promise<Record<string, unknown> | null> => {
    let res
    try {
      res = await fetch('/me/usage', {
        method: 'GET',
        headers: { 'X-Requested-With': 'Ziflo', Accept: 'application/json' },
      })
    } catch {
      return null
    }
    if (res.status === 401) {
      loginRequired.value = true
      return null
    }
    if (!res.ok) return null
    try {
      return (await res.json()) as Record<string, unknown> | null
    } catch {
      return null
    }
  }

  const blockBeforeSocket = (message: string) => {
    callBlocked.value = message
    errorMessage.value = ''
    statusMessage.value = ''
    status.value = 'idle'
    dispatchPhase('reset')
  }

  const startCall = async (topic?: unknown, opts?: { reconnect?: boolean }) => {
    const reconnecting = opts?.reconnect === true
    if (status.value !== 'idle' && status.value !== 'error' && !(reconnecting && status.value === 'reconnecting')) {
      return
    }

    // Pre-flight before ANY mic/socket work. A 401 switches to the login
    // screen; a live call or an exhausted budget blocks with specific copy.
    callBlocked.value = ''
    loginRequired.value = false
    timeLimitReached = false
    serverDraining = false
    const usage = await fetchUsage()
    if (loginRequired.value) return
    // BYOK: a call cannot start without a stored key. Blocking here avoids a
    // pointless socket upgrade; the WS gate still refuses independently.
    // Only a definitively-signed-in account is gated: a store driven without
    // the auth shell (tests, embedders) must keep its old behaviour, and the
    // WS gate refuses keyless calls authoritatively either way.
    if (!reconnecting) {
      const auth = useAuth()
      // A real account is the precondition: `user` comes from /auth/me's own
      // payload. A store driven without the auth shell (tests, embedders) has
      // no user and keeps its previous behaviour; the WS gate still refuses
      // keyless calls authoritatively.
      if (auth.state.value === 'ready' && auth.user.value) {
        if (!auth.hasApiKey.value) await auth.loadApiKeyMeta()
        if (!auth.hasApiKey.value) {
          blockBeforeSocket(t('auth.apiKeyMissing'))
          showSettings.value = true
          return
        }
      }
    }
    if (usage) {
      // A reconnect resumes a call this user already owns; the old slot may
      // still read active for a beat. The WS gate is authoritative there, so
      // only a fresh call is blocked by callActive.
      if (!reconnecting && usage.callActive === true) {
        blockBeforeSocket(t('call.alreadyActive'))
        return
      }
      if (
        (typeof usage.callsLeft === 'number' && usage.callsLeft <= 0) ||
        (typeof usage.minutesLeft === 'number' && usage.minutesLeft <= 0)
      ) {
        blockBeforeSocket(t('call.quotaExceeded'))
        return
      }
    }

    userEndedCall = false
    if (reconnectTimer) {
      clearTimeout(reconnectTimer)
      reconnectTimer = null
    }

    // Welcome-view topic choice: explicit string updates the stored topic
    // (Surprise me / empty normalizes to ''), undefined reuses the last
    // stored topic so "Try Again" retries with the same prompt.
    if (topic !== undefined) {
      selectedTopic.value = normalizeTopic(topic)
    }
    const effectiveTopic = selectedTopic.value

    isTalking.value = false
    aiTurnActive.value = false
    expectingMoreChunks = false
    currentTurnSuggestions.value = null
    if (aiGapTimer) {
      clearTimeout(aiGapTimer)
      aiGapTimer = null
    }
    isWaitingAi.value = false
    clearWaitingAiTimer()
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    pttChunkCount = 0
    pttVoicedCount = 0
    droppedChunkCount = 0
    // New session, new socket: no activity can be open on it.
    activityOpen = false
    resetActivityClock()
    cancelEmptyVoiceSweeper()
    clearAllTurnTimers()
    resetInterruptState()
    status.value = 'connecting'
    dispatchPhase('connect')
    statusMessage.value = 'Starting microphone & speaker...'
    errorMessage.value = ''
    // A reconnect continues the same conversation: keep the transcript the
    // learner already has. A fresh call starts a pristine stream.
    if (!reconnecting) {
      messages.value = []
      nextMsgId = 1
      syncTranscript()
    }

    try {
      // 1. Initialize audio player context ON USER GESTURE (crucial for Chrome autoplay policy!)
      await player.initContext()

      // 2. Start audio recorder with intelligent noise gate
      await recorder.startRecording((pcmBuffer, rms) => {
        if (!ws || ws.readyState !== WebSocket.OPEN) {
          warn('mic.chunk_dropped', { reason: 'ws_not_open' })
          return
        }

        // §7.6 text mode: recorder may stay running but every mic chunk is
        // gated/dropped. No turn_start/turn_complete, isTalking stays false
        // (forced by the isTalking watcher), barge-in disabled via tryBargeIn.
        // WS stays open for text_chunk + audio/transcript.
        if (micMode.value === 'text') {
          droppedChunkCount++
          if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
            debug('mic.chunk_dropped', { reason: 'text_mode', dropped: droppedChunkCount })
          }
          return
        }

        if (micMode.value === 'push_to_talk') {
          // Tap mode timing runs before the gate so silence/no-voice guards
          // still advance while no audio is forwarded. It may end the turn,
          // which flips isTalking (watcher sends or cancels).
          if (talkTrigger.value === 'tap' && isTalking.value) {
            if (tickTapTimers(rms, Date.now())) return
          }

          // In push-to-talk, only send when user is holding the button
          if (isTalking.value) {
            // User is speaking: if Kai audio is not physically playing, clear lingering AI turn state
            if (!player.isPlaying.value && aiTurnActive.value) {
              aiTurnActive.value = false
              expectingMoreChunks = false
              if (aiGapTimer) {
                clearTimeout(aiGapTimer)
                aiGapTimer = null
              }
            }

            // If Kai is speaking: respect interruption toggle + RMS debounce.
            if (player.isPlaying.value) {
              if (!allowInterruption.value) {
                droppedChunkCount++
                // Tap mode: the tap was accepted but cannot barge in. Tell the
                // user why instead of failing silently, then cancel the turn so
                // the mic does not sit open while Kai talks.
                if (talkTrigger.value === 'tap') {
                  cancelTapTurn('Tutor is speaking. Turn on Interrupt in Settings to talk over them')
                  return
                }
                if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
                  debug('ptt.blocked', { reason: 'kai_speaking_interrupt_off' })
                }
                return
              }
              // Require debounced loud voice (same as open-mic) to avoid
              // false triggers on silence/noise while button is held.
              if (!tryBargeIn(rms, noiseThreshold.value, 'ptt')) {
                // Not yet confirmed as barge-in: gate until streak passes.
                // Still count as dropped for diagnostics.
                droppedChunkCount++
                return
              }
              // tryBargeIn stops local playback before returning true, so Kai's
              // audio is already cut here — mic chunks are forwarded after.
            }
            pttChunkCount++
            // Leading silence is still streamed (ASR needs the speech onset),
            // but only a chunk above the gate opens the user's voice bubble.
            if (rms >= noiseThreshold.value) {
              if (pttVoicedCount === MIN_PTT_VOICED_CHUNKS - 1) ensureUserPlaceholder()
              if (rms >= MIN_SPEECH_RMS) {
                pttVoicedCount++
              }
            }
            // Deferred press (Interrupt OFF over Kai) or a repaired activity:
            // the first forwarded chunk opens the turn before any audio lands,
            // so Gemini always sees activityStart ahead of the first chunk.
            ensureTurnStarted('ptt-first-chunk')
            if (pttChunkCount <= 3 || pttChunkCount % 25 === 1) {
              debug('mic.chunk_sent', { chunk: pttChunkCount, bytes: pcmBuffer.byteLength, rms: Number(rms.toFixed(4)) })
            }
            ws.send(pcmBuffer)
          } else {
            droppedChunkCount++
            if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
              debug('mic.chunk_dropped', { reason: 'ptt_not_held', dropped: droppedChunkCount })
            }
          }
          return
        }

        // Open-mic mode: stream continuously so the model sees speech +
        // silence context. Gate only drops leading silence; once speech
        // starts we keep streaming a short trailing tail, then auto-send
        // turn_complete after ~1.2s of silence (same as PTT release:
        // trailing silence + turn_complete -> activityEnd). The local silence
        // timers are unchanged; only the turn boundary is now explicit,
        // because server-side auto-VAD is disabled.
        const now = Date.now()
        const thresh = noiseThreshold.value

        // While Kai speaks: only barge-in audio passes (if toggle ON).
        if (player.isPlaying.value) {
          if (!allowInterruption.value) {
            openGatedCount++
            if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
              debug('mic.chunk_dropped', { reason: 'kai_speaking_interrupt_off' })
            }
            return
          }
          if (tryBargeIn(rms, thresh, 'open-mic')) {
            const isNewUserTurn = !openTurnActive
            if (isNewUserTurn) {
              currentTurnSuggestions.value = null
              ensureUserPlaceholder()
            }
            // Open the activity before the barge-in chunk reaches Gemini.
            ensureTurnStarted('open-mic-barge-in')
            openSentCount++
            openTurnActive = true
            openLastVoiceAt = now
            if (openSentCount <= 3 || Date.now() - openLastLogAt > 3000) {
              openLastLogAt = Date.now()
              debug('mic.chunk_sent', { chunk: openSentCount, bytes: pcmBuffer.byteLength, rms: Number(rms.toFixed(4)), interrupting: true })
            }
            ws.send(pcmBuffer)
            return
          }
          // Not loud enough to barge in -> treat as background.
          openGatedCount++
          if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
            debug('mic.chunk_dropped', { reason: 'below_interrupt_threshold' })
          }
          return
        }

        // Kai is listening: normal voice gate.
        // Opening a brand-new open-mic turn requires sustained speech energy
        // (2 consecutive chunks >= max(thresh, MIN_SPEECH_RMS)) so clicks,
        // room hum, or speaker tails do not open phantom turns that make
        // Gemini repeat its previous response. Once active, any chunk >= thresh
        // keeps the turn alive so soft word endings are preserved.
        const onsetThresh = Math.max(thresh, MIN_SPEECH_RMS)
        const voicePassed = openTurnActive
          ? rms >= thresh
          : (() => {
              if (rms >= onsetThresh) {
                openVoiceStreak++
                return openVoiceStreak >= OPEN_MIC_STREAK_NEEDED
              }
              openVoiceStreak = 0
              return false
            })()

        if (voicePassed) {
          if (aiTurnActive.value) {
            aiTurnActive.value = false
            expectingMoreChunks = false
            if (aiGapTimer) {
              clearTimeout(aiGapTimer)
              aiGapTimer = null
            }
          }
          const isNewUserTurn = !openTurnActive
          if (isNewUserTurn) {
            currentTurnSuggestions.value = null
            ensureUserPlaceholder()
          }
          ensureTurnStarted('open-mic-speech')
          openSentCount++
          openTurnActive = true
          openVoiceStreak = 0
          openLastVoiceAt = now
          if (openSentCount <= 3 || Date.now() - openLastLogAt > 3000) {
            openLastLogAt = Date.now()
            debug('mic.chunk_sent', { chunk: openSentCount, bytes: pcmBuffer.byteLength, rms: Number(rms.toFixed(4)) })
          }
          ws.send(pcmBuffer)
          return
        }

        // Below threshold: if mid-turn, keep streaming the full trailing
        // tail until turn end so Gemini VAD gets proper end-of-speech context.
        if (openTurnActive && now - openLastVoiceAt < 1200) {
          openSentCount++
          ws.send(pcmBuffer)
          return
        }

        // Prolonged silence after speech -> auto end turn (like PTT release).
        if (openTurnActive && now - openLastVoiceAt >= 1200) {
          debug('turn.open_mic_silence', { chunks: openSentCount, silence_ms: 1200 })
          sendTurnEnd('open-mic-silence')
          openTurnActive = false
          openVoiceStreak = 0
          openSentCount = 0
          openGatedCount = 0
          return
        }

        // Pure silence / background: gate it, log sparingly.
        openGatedCount++
        if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
          debug('mic.silence_gated', { gated: openGatedCount })
        }
      }, handleStreamEnded)

      // 3. Connect WebSocket to Go backend with target language, level,
      // voice, persona + dynamic topic + style toggle query params
      const params = new URLSearchParams({
        lang: targetLanguage.value,
        level: userLevel.value,
        accent: accent.value,
        voice: voice.value,
        character: character.value,
      })
      if (effectiveTopic) {
        params.set('topic', effectiveTopic)
      }
      if (styleSuggestions.value) {
        params.set('style', '1')
      }
      if (reconnecting) {
        params.set('resume', '1')
      }
      const wsUrl = resolveWsUrl(params)
      info('ws.connecting')
      ws = new WebSocket(wsUrl)
      ws.binaryType = 'arraybuffer'

      // Shared fatal-error path: stop mic/speaker, close socket, surface error.
      // Prevents leaked recording and quota burn on half-dead backends.
      const cleanupMedia = () => {
        try {
          recorder.stopRecording()
        } catch {}
        try {
          player.stopAll()
        } catch {}
        aiTurnActive.value = false
        expectingMoreChunks = false
        if (aiGapTimer) {
          clearTimeout(aiGapTimer)
          aiGapTimer = null
        }
        isWaitingAi.value = false
        clearWaitingAiTimer()
        openTurnActive = false
        openSentCount = 0
        openGatedCount = 0
        pttChunkCount = 0
        pttVoicedCount = 0
        droppedChunkCount = 0
        // The socket is going away: whatever activity was open dies with it,
        // so the next session starts clean instead of suppressing activityStart.
        activityOpen = false
        resetActivityClock()
    cancelEmptyVoiceSweeper()
    clearAllTurnTimers()
    resetInterruptState()
    lastTurnCompleteId = null
      }
      const handleFatalError = (message: string) => {
        cleanupMedia()
        isTalking.value = false
        // No placeholder bubbles on error: drop empty voice captures, freeze
        // any half-streamed bubble in place, and clear pending spinners so no
        // "Voice note" pill, connecting skeleton content, or "Checking…"
        // lingers under the error card. Real text is preserved.
        dropEmptyVoicePlaceholders()
        for (const m of messages.value) {
          m.streaming = false
          if (m.feedbackStatus === 'pending') delete (m as Partial<ChatMsg>).feedbackStatus
        }
        syncTranscript()
        if (ws) {
          const sock = ws
          ws = null
          try {
            sock.close()
          } catch {}
        }
        status.value = 'error'
        dispatchPhase('fail')
        statusMessage.value = ''
        errorMessage.value = message
      }

      // In-socket refusal codes are specific states, not the generic error
      // card. Stop media and close the socket cleanly, keep the copy specific,
      // and never reconnect: the refusal is authoritative ("no call now").
      const handleCallRefusal = (code: string, message: string) => {
        callBlocked.value = message
        errorMessage.value = ''
        userEndedCall = true
        cleanupMedia()
        isTalking.value = false
        dropEmptyVoicePlaceholders()
        for (const m of messages.value) {
          m.streaming = false
          if (m.feedbackStatus === 'pending') delete (m as Partial<ChatMsg>).feedbackStatus
        }
        syncTranscript()
        if (ws) {
          const sock = ws
          ws = null
          try {
            sock.close()
          } catch {}
        }
        status.value = 'idle'
        statusMessage.value = ''
        dispatchPhase('reset')
        info('call.refused', { code })
      }

      ws.onopen = () => {
        info('ws.connected')
        reconnectAttempts = 0
        statusMessage.value = `Connected to server, preparing ${character.value || 'your tutor'}...`
      }

      ws.onmessage = (event) => {
        try {
          const msg = JSON.parse(event.data)

          switch (msg.type) {
            case 'status':
              // First status frame carries the server-minted session id.
              if (typeof msg.session_id === 'string' && msg.session_id) {
                sessionId = msg.session_id
                // Stamp the id on every subsequent record (TRC-4).
                setSession(sessionId)
              }
              if (msg.status === 'listening') {
                // Resume path: explicit listening after reconnect.
                aiTurnActive.value = false
                expectingMoreChunks = false
                if (aiGapTimer) {
                  clearTimeout(aiGapTimer)
                  aiGapTimer = null
                }
                status.value = 'listening'
                dispatchPhase('connected')
                statusMessage.value = msg.message || `${character.value || 'Tutor'} is listening...`
              } else if (msg.status === 'connecting') {
                status.value = 'connecting'
                statusMessage.value = msg.message || 'Connecting to Gemini Live...'
              } else if (msg.status === 'reconnecting') {
                // Transparent resume: the server reset the Gemini connection (~10 min).
                // Keep mic/speaker running, do not throw an error.
                status.value = 'reconnecting'
                dispatchPhase('reconnect')
                statusMessage.value = msg.message || `Reconnecting to ${character.value || 'your tutor'}...`
                info('ws.reconnecting')
              }
              break

            case 'audio':
              if (msg.data) {
                dispatchPhase('tutor_audio')
                isWaitingAi.value = false
                clearWaitingAiTimer()
                expectingMoreChunks = true
                if (aiGapTimer) {
                  clearTimeout(aiGapTimer)
                  aiGapTimer = null
                }
                // New AI turn: allow future barge-in again.
                if (!aiTurnActive.value) {
                  aiTurnActive.value = true
                  interruptedThisTurn = false
                  interruptStreak = 0
                }
                player.playChunk(msg.data)
              }
              break

            case 'transcript':
              if (msg.message) {
                // Debug: input transcription timing relative to our activityEnd.
                // Length only — the transcript text is never logged.
                if (msg.speaker === 'user') {
                  const delta = lastTurnEndAt ? Date.now() - lastTurnEndAt : -1
                  debugLog('input.transcript', `delta-after-activityEnd=${delta}ms chars=${String(msg.message).length}`)
                }
                appendChatMessage(
                  typeof msg.speaker === 'string' ? msg.speaker : '',
                  msg.message,
                  typeof msg.turn_id === 'number' && msg.turn_id > 0 ? msg.turn_id : undefined
                )
              }
              break

            case 'learning_feedback': {
              // Shape only: the payload contains the learner's own words.
              debug('learning.feedback_received', {
                turn_id: msg.turn_id,
                status: msg.status,
                errors: Array.isArray(msg.errors) ? msg.errors.length : 0,
                has_suggestions: Boolean(msg.suggestions),
              })
              const latestUserTurn = [...messages.value].reverse().find((m) => m.role === 'user' && m.turnId !== undefined)?.turnId
              if (msg.suggestions && (typeof msg.turn_id !== 'number' || latestUserTurn === undefined || msg.turn_id >= latestUserTurn)) {
                currentTurnSuggestions.value = msg.suggestions
              }
              // Turn-addressed delivery: the frame names the turn it describes,
              // so a correction that lands after Kai already replied still
              // annotates the right bubble. Without an id (older server) fall
              // back to the newest user turn that has not been resolved yet.
              const turnId = typeof msg.turn_id === 'number' && msg.turn_id > 0
                ? msg.turn_id
                : newestPendingUserTurnId()
              if (turnId === null) {
                warn('learning.feedback_unaddressable')
                break
              }
              resolveFeedback(turnId, msg)
              // Often learning_feedback is sent at the very end of the AI turn.
              // If audio has already drained from playout, clear any lingering gap timer and active turn.
              if (!player.isPlaying.value && !aiGapTimer) {
                aiTurnActive.value = false
                expectingMoreChunks = false
              }
              break
            }

            case 'learning_feedback_enhancement': {
              // Event 2 of 2. Delivered separately from the correction so the
              // learner never waits for it. Always turn-addressed: an
              // enhancement applied to the wrong bubble would be worse than no
              // enhancement at all, so a frame without a turn id is dropped
              // rather than guessed at.
              const eTurnId = typeof msg.turn_id === 'number' && msg.turn_id > 0
                ? msg.turn_id
                : null
              if (eTurnId === null) {
                warn('learning.enhancement_unaddressable')
                break
              }
              const enhancement = parseEnhancement(msg.enhancement ?? msg)
              if (!enhancement) break
              // Race: the learner may have already moved on. The frame still
              // belongs to its turn, so it is attached there and nowhere else.
              // If that turn is gone (scrolled out of the kept window), drop it.
              const eTarget = findTurnMessage(eTurnId)
              if (!eTarget) {
                debug('learning.enhancement_orphaned', { turn_id: eTurnId })
                break
              }
              eTarget.enhancement = enhancement
              eTarget.enhancementPending = false
              // Dogfooding: a card was shown for this turn. Starts the
              // ignored clock; expand/dismiss are logged by the panel.
              // Counts only: turn id, alternative count, correction presence.
              const dogTurn = eTarget.turnId ?? eTurnId
              enhancementDogfood.shown(dogTurn, enhancement.alternatives.length, !!eTarget.turnCorrection)
              enhancementDogfood.sweep(dogTurn)
              debug('learning.enhancement_received', {
                turn_id: eTurnId,
                alternatives: enhancement.alternatives.length,
              })
              break
            }

            case 'interrupted':
              info('turn.interrupted')
              debugLog('interrupted', `activityOpen=${activityOpen}`)
              expectingMoreChunks = false
              if (aiGapTimer) {
                clearTimeout(aiGapTimer)
                aiGapTimer = null
              }
              player.stopAll()
              aiTurnActive.value = false
              isWaitingAi.value = false
        clearWaitingAiTimer()
              // §7.7: freeze the cut-off Kai bubble with …; next user
              // transcript starts (or reuses) the barge-in user bubble.
              finalizeInterruptedKai()
              ensureUserPlaceholder()
              // Keep interruptedThisTurn=true until next AI audio chunk so a
              // single transient cannot re-trigger an interrupt storm.
              interruptStreak = 0
              lastTurnCompleteId = null
              break

            case 'turn_complete':
              debug('turn.complete')
              // Duplicate delivery for the same turn: already finalized, so
              // there is nothing to do and no bubble may be touched.
              if (typeof msg.turn_id === 'number' && msg.turn_id === lastTurnCompleteId) {
                debugLog('reply.turn_complete_duplicate', `turn_id=${msg.turn_id}`)
                break
              }
              if (typeof msg.turn_id === 'number') lastTurnCompleteId = msg.turn_id
              // The server echoes the id it acted on. If it differs from ours,
              // the two sides disagree about which turn this reply belongs to —
              // surface it instead of silently trusting the local counter.
              if (typeof msg.turn_id === 'number' && msg.turn_id !== turnSeq) {
                debugLog('reply.turn_complete', `divergence server=${msg.turn_id} client=${turnSeq}`)
              } else {
                debugLog('reply.turn_complete', `turnSeq=${turnSeq}`)
              }
              expectingMoreChunks = false
              if (aiGapTimer) {
                clearTimeout(aiGapTimer)
                aiGapTimer = null
              }
              // If audio has already drained from playout queue, clear aiTurnActive immediately
              if (!player.isPlaying.value) {
                aiTurnActive.value = false
              }
              isWaitingAi.value = false
        clearWaitingAiTimer()
              dispatchPhase('tutor_done')
              dropEmptyVoicePlaceholders()
              finalizeAllStreaming()
              // The turn ended, but input transcription can still trail in.
              // Settle the newest user turn on its quiet-period timer instead
              // of declaring the sentence final here.
              const lastUser = [...messages.value].reverse().find((m) => m.role === 'user' && m.text)
              if (lastUser) {
                const id = lastUser.turnId ?? turnSeq
                if (lastUser.turnId === undefined) lastUser.turnId = id
                tutorTurnDone.add(id)
                if (msg.feedback_pending === true && lastUser.feedbackStatus === 'pending') {
                  awaitingRetryFeedback.add(id)
                  armTranscriptSettle(id)
                } else if (lastUser.transcriptFinal && lastUser.feedbackStatus === 'pending' && !awaitingRetryFeedback.has(id)) {
                  clearTurnTimer(correctionWindows, id)
                  resolveMissingVerdict(id)
                } else {
                  armTranscriptSettle(id)
                }
              } else {
                for (const m of messages.value) {
                  if (m.role === 'user' && !m.correction && m.feedbackStatus === 'pending') {
                    if (isMetaUtterance(m.text)) {
                      m.feedbackStatus = 'not_applicable'
                      delete m.turnCorrection
                      delete m.feedback
                      delete m.analysis
                    } else if (m.turnId !== undefined) {
                      applyUnavailableToTurn(m.turnId, 'turn_complete_without_feedback')
                    } else {
                      m.feedbackStatus = 'unavailable'
                      delete m.turnCorrection
                      delete m.feedback
                      delete m.analysis
                    }
                  }
                }
              }
              resetInterruptState()
              break

            case 'call_time_limit': {
              // Non-fatal one-minute warning. Keep the socket up and the call
              // in its current state; a later close is a normal end (see
              // onclose), never a reconnect or an error card.
              const seconds = typeof msg.remaining_seconds === 'number' ? msg.remaining_seconds : 60
              timeLimitReached = true
              showNotice(t('call.timeLimit', { seconds }))
              info('call.time_limit_notice', { remaining_seconds: seconds })
              break
            }

            case 'error':
              if (msg.code === 'call_already_active') {
                handleCallRefusal('call_already_active', t('call.alreadyActive'))
                break
              }
              if (msg.code === 'quota_exceeded') {
                handleCallRefusal('quota_exceeded', t('call.quotaExceeded'))
                break
              }
              if (msg.code === 'key_required' || msg.code === 'key_unreadable') {
                // BYOK: nothing was charged and no provider call ran. Send the
                // learner straight to the settings panel (which hosts the key
                // form) instead of a dead-end error card.
                handleCallRefusal(msg.code, errorMessageFor(msg.code, msg.message))
                showSettings.value = true
                break
              }
              if (msg.code === 'upstream_rate_limited') {
                // Slow down, not a failure: the tutor is throttled, the call
                // stays up and the learner keeps talking. Never fatal.
                showNotice(errorMessageFor(msg.code, msg.message))
                break
              }
              if (msg.code === 'email_unverified') {
                // Refused before any provider work, so nothing was charged.
                // The banner in the app owns the fix; this is the call-side
                // explanation.
                handleCallRefusal('email_unverified', t('call.emailUnverified'))
                break
              }
              if (msg.code === 'server_draining') {
                serverDraining = true
                info('ws.server_draining')
                handleFatalError(t('call.serverDraining'))
                break
              }
              error('server.error', {
                code: msg.code ?? 'unknown',
                message_chars: typeof msg.message === 'string' ? msg.message.length : 0,
              })
              handleFatalError(errorMessageFor(msg.code, msg.message))
              break
          }
        } catch (err) {
          error('ws.message_parse_failed', { err: String(err) })
        }
      }

      ws.onerror = (err) => {
        // onerror is always followed by onclose. Surfacing a fatal error here
        // would suppress the reconnect branch below, so it only logs.
        error('ws.error', { err: String(err) })
      }

      ws.onclose = (event) => {
        const closeCode = event?.code
        info('ws.closed', { code: closeCode })
        // Always release media and clear socket, even when status is already
        // 'error' (e.g. backend-initiated close after Gemini error). Branch only
        // the user-visible status transition.
        const prev = status.value
        const sockWasOurs = ws !== null
        cleanupMedia()
        ws = null
        isTalking.value = false
        if (prev === 'idle') return
        if (prev === 'error') return
        if (timeLimitReached) {
          // The backend closed after the one-minute notice: this is a normal
          // end with the conversation summary intact, not a dropped call.
          timeLimitReached = false
          userEndedCall = true
          status.value = 'idle'
          statusMessage.value = t('call.ended')
          return
        }
    // Internal status is only idle/connecting/reconnecting/listening/error ('speaking'
    // exists solely on derived currentStatus), so check the real states.
        const wasActive = prev === 'connecting' || prev === 'reconnecting' || prev === 'listening'
        if (wasActive || sockWasOurs) {
          // Unexpected drop (not user hangup via endCall which nulls ws first).
          // Same rule as fatal errors: no placeholder bubbles under the card.
          dropEmptyVoicePlaceholders()
          for (const m of messages.value) {
            m.streaming = false
            if (m.feedbackStatus === 'pending') delete (m as Partial<ChatMsg>).feedbackStatus
          }
          syncTranscript()
          if (shouldAttemptReconnect({
            userEnded: userEndedCall,
            wasActive,
            attempt: reconnectAttempts,
            closeCode,
            serverDraining,
          })) {
            reconnectAttempts++
            const delay = reconnectDelayMs(reconnectAttempts)
            status.value = 'reconnecting'
            statusMessage.value = 'Connection lost — reconnecting...'
            dispatchPhase('reconnect')
            info('ws.reconnect_scheduled', { attempt: reconnectAttempts, delay_ms: delay })
            reconnectTimer = setTimeout(() => {
              reconnectTimer = null
              void startCall(undefined, { reconnect: true })
            }, delay)
            return
          }
          const isDraining = closeCode === WS_CLOSE_GOING_AWAY || serverDraining
          serverDraining = false
          status.value = 'error'
          statusMessage.value = ''
          if (isDraining) {
            errorMessage.value = t('call.serverDraining')
          } else if (!errorMessage.value) {
            errorMessage.value = 'Lost connection to the server. Please restart the call.'
          }
        } else {
          status.value = 'idle'
          statusMessage.value = 'Call ended'
        }
      }
    } catch (err: any) {
      const msg = err?.message || 'Failed to access microphone or audio'
      aiTurnActive.value = false
      expectingMoreChunks = false
      if (aiGapTimer) {
        clearTimeout(aiGapTimer)
        aiGapTimer = null
      }
      openTurnActive = false
      cancelEmptyVoiceSweeper()
      clearAllTurnTimers()
      recorder.stopRecording()
      player.stopAll()
      player.close()
      if (ws) {
        try { ws.close() } catch (_) {}
        ws = null
      }
      isTalking.value = false
      dropEmptyVoicePlaceholders()
      for (const m of messages.value) {
        m.streaming = false
        if (m.feedbackStatus === 'pending') delete (m as Partial<ChatMsg>).feedbackStatus
      }
      syncTranscript()
      status.value = 'error'
      statusMessage.value = ''
      errorMessage.value = msg
    }
  }

  const endCall = () => {
    userEndedCall = true
    reconnectAttempts = 0
    if (reconnectTimer) {
      clearTimeout(reconnectTimer)
      reconnectTimer = null
    }
    isTalking.value = false
    dispatchPhase('reset')
    status.value = 'idle'
    statusMessage.value = ''
    messages.value = []
    syncTranscript()
    errorMessage.value = ''
    callBlocked.value = ''
    loginRequired.value = false
    timeLimitReached = false
    serverDraining = false
    aiTurnActive.value = false
    expectingMoreChunks = false
    if (aiGapTimer) {
      clearTimeout(aiGapTimer)
      aiGapTimer = null
    }
    isWaitingAi.value = false
    clearWaitingAiTimer()
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    pttChunkCount = 0
    pttVoicedCount = 0
    droppedChunkCount = 0
    // Session is over: no activity survives it.
    activityOpen = false
    resetActivityClock()
    cancelEmptyVoiceSweeper()
    clearAllTurnTimers()
    resetInterruptState()

    if (ws) {
      // Prevent onclose from overriding our intentional idle state.
      const sock = ws
      ws = null
      if (sock.readyState === WebSocket.OPEN) {
        try { sock.send(JSON.stringify({ type: 'session_end' })) } catch (_) {}
      }
      try { sock.close() } catch (_) {}
    }

    recorder.stopRecording()
    player.stopAll()
    player.close()
  }

  // Mute mid-turn would otherwise starve the open-mic silence timer (onChunk
  // is gated in the recorder), leaving the turn stuck active. End/cancel it.
  watch(recorder.isMuted, (muted) => {
    if (!muted || !ws || ws.readyState !== WebSocket.OPEN) return
    if (micMode.value === 'open_mic' && openTurnActive) {
      sendTurnEnd('mute-mid-turn')
      openTurnActive = false
      openSentCount = 0
      openGatedCount = 0
    }
    // Tap mode: no chunks reach the callback while muted, so the silence
    // timer would freeze and leave the mic "recording" forever.
    if (talkTrigger.value === 'tap' && isTalking.value) {
      debug('mic.muted_mid_turn')
      isTalking.value = false
    }
    // Safety net: mute during a hold that never voiced (no release will carry
    // a real turn) must not strand an open activity on Gemini.
    if (micMode.value === 'push_to_talk' && !isTalking.value) {
      cancelOpenTurn('mute-mid-turn')
    }
  })

  const sendText = (text: string) => {
    const trimmed = text.trim()
    if (!trimmed) return
    currentTurnSuggestions.value = null
    // Optimistic user bubble: snappy text mode even before server echo.
    // Backend does not echo text_chunk as user transcript, so no duplicate.
    // Finalize ALL streaming bubbles first (including a live Kai bubble) so
    // the next Kai chunk opens exactly one streaming bubble — no dual
    // Kai-streaming. No `…` here: text is an interjection, audio continues.
    finalizeAllStreaming()
    dropEmptyVoicePlaceholders()
    isWaitingAi.value = true
    clearWaitingAiTimer()
    waitingAiTimer = setTimeout(() => {
      if (isWaitingAi.value) {
        debug('turn.ai_timeout', { timeout_ms: 6000, mode: 'text' })
        isWaitingAi.value = false
        clearWaitingAiTimer()
      }
    }, 6000)
    const capped = trimmed.length > MAX_BUBBLE_CHARS ? trimmed.slice(0, MAX_BUBBLE_CHARS) : trimmed
    // Typed turns are complete the moment they are sent: there is no ASR
    // stream to wait for, so the correction may apply immediately.
    turnSeq++
    setTurn(turnSeq)
    pushCapped({
      id: nextMsgId++,
      role: 'user',
      text: capped,
      streaming: false,
      turnId: turnSeq,
      transcriptFinal: true,
      feedbackStatus: 'pending',
    })
    // The words are final, the verdict is not. Arm the bounded checking window
    // now so a verdict that never arrives still resolves the bubble; the
    // quiet-period settle is a no-op for an already-final transcript.
    armTranscriptSettle(turnSeq)
    syncTranscript()
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(
        JSON.stringify({
          type: 'text_chunk',
          turn_id: turnSeq,
          data: { text: trimmed },
        })
      )
    }
  }

  // Session-wide correction records, oldest first. The chat shows a light
  // indicator per bubble; the notes panel renders these as full cards. One
  // source means the two areas can never disagree or duplicate content.
  const sessionCorrections = computed<TurnCorrection[]>(() =>
    messages.value
      .filter((m) => m.role === 'user' && m.turnCorrection)
      .map((m) => m.turnCorrection as TurnCorrection)
  )

  const toggleCorrectionSaved = (turnId: number) => {
    const target = findTurnMessage(turnId)
    if (!target?.turnCorrection) return
    target.turnCorrection.saved = !target.turnCorrection.saved
  }

  // Own the hang-up lifecycle: auth loss (logout, expired session,
  // delete-account) must end the call even when /app is unmounted — e.g. the
  // user signs out from /settings mid-call. UI shells keep their own watchers
  // for the mounted case, but the singleton is the backstop so no WebSocket,
  // microphone stream, or history ever survives the session that justified it
  // (or leaks into the next account on a shared device). endCall is
  // idempotent, so firing alongside a shell watcher is harmless.
  watch(
    () => useAuth().state.value,
    (s, prev) => {
      if (prev === 'ready' && s !== 'ready') endCall()
    }
  );

  const updateLiveContext = (patch: { level?: string; accent?: string; topic?: string }) => {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: 'update_context', data: patch }))
    }
  }

  return {
    status: currentStatus,
    phase,
    phaseLabel: phaseLabelText,
    phaseDotClass,
    conversationState,
    rawStatus: status,
    statusMessage,
    errorMessage,
    callBlocked,
    loginRequired,
    transcript,
    targetLanguage,
    userLevel,
    accent,
    character,
    persona: character,
    voice,
    selectedTopic,
    updateLiveContext,
    micMode,
    talkTrigger,
    styleSuggestions,
    isTalking,
    tapWarning,
    notice,
    noiseThreshold,
    allowInterruption,
    isMuted: recorder.isMuted,
    userVolume: recorder.volume,
    aiVolume: player.aiVolume,
    startCall,
    endCall,
    sendText,
    showSettings,
    toggleSettings,
    closeSettings,
    toggleMute: recorder.toggleMute,
    messages,
    currentTurnSuggestions,
    sessionCorrections,
    toggleCorrectionSaved,
    clearMessages,
    focusSpeaker,
    focusText,
  }
}

// Task 5 integration: the shell (TopNav/Reset/Focus/timer) and ChatPage must
// operate on ONE live session. A plain per-call composable gives each caller
// an independent status/ws, so Reset/Focus would act on a dead instance.
// Lazily share a single created session; all exported names/types verbatim.
// Watchers register once inside createLiveSession, so sharing adds no dupes.
let sharedSession: ReturnType<typeof createLiveSession> | null = null

export function useLiveSession() {
  if (!sharedSession) sharedSession = createLiveSession()
  return sharedSession
}

