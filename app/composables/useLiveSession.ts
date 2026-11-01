import { ref, computed, watch } from 'vue'
import { useAudioRecorder } from './useAudioRecorder'
import { useAudioPlayer } from './useAudioPlayer'
import { parseAndValidateAnalysis, isMetaUtterance, type TurnAnalysis } from '~/utils/analysisValidator'
import { evaluateTapTick } from '~/utils/tapTimers'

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
export type FeedbackStatus = 'pending' | 'good' | 'corrected' | 'not_applicable'

export const TALK_TRIGGER_KEY = 'ziflo.talkTrigger'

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
  stage_1?: Array<{ text: string; translation_id?: string }>
  stage_2?: Array<{ text: string; translation_id?: string }>
  stage_3?: Array<{ text: string; translation_id?: string }>
}

export type ChatMsg = {
  id: number
  role: 'kai' | 'user' | 'system'
  text: string
  streaming: boolean
  isVoice?: boolean
  // In-flight voice capture lives off-screen until the first transcript word
  // lands. While true the message is bookkeeping state, never rendered —
  // this is what makes a noise-only hold structurally unable to paint a
  // "Voice note" pill.
  hidden?: boolean
  analysis?: TurnAnalysis
  correction?: {
    original: string
    replacement: string
    category?: string
  }
  feedback?: string
  feedbackDismissed?: boolean
  feedbackStatus?: FeedbackStatus
  assisted?: boolean
}

export const INITIAL_CONVERSATION_MESSAGES: ChatMsg[] = [
  {
    id: 1,
    role: 'kai',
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
    role: 'kai',
    text: 'Oh, fun! What did you buy there?',
    streaming: false,
  },
]

export const GREETING_TEXT = "Hi! I'm Kai. What would you like to talk about today?"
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
  upstream_unavailable: 'Kai could not reach the tutor service. Please retry.',
  upstream_error: 'The tutor service rejected the request. Please restart the call.',
  session_lost: 'Lost connection to Kai. Please restart the call.',
  reconnect_exhausted: 'Could not reconnect to Kai. Please restart the call.',
  config_missing_key: 'The tutor service is not configured. Please contact support.',
  session_max_lifetime: 'Session time limit reached. Please start a new call.',
  internal: 'Something went wrong. Please restart the call.',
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

export function greetingFor(persona: string) {
  const name = (persona || 'Kai').trim() || 'Kai'
  return `Hi! I'm ${name}. What would you like to talk about today?`
}

function createLiveSession() {
  const status = ref<SessionStatus>('idle')
  const statusMessage = ref('')
  const errorMessage = ref('')
  const transcript = ref('')
  const targetLanguage = ref('English')
  const userLevel = ref('Intermediate')
  const persona = ref<string>('Kai')
  const voice = ref<string>('Aoede')
  // Topic chosen on the welcome view. '' = surprise / no preset (Gemini picks).
  const selectedTopic = ref('')
  const micMode = ref<MicMode>('push_to_talk')
  // Gesture for push_to_talk only. Defaults to hold so existing users see no
  // behaviour change until they opt in via Settings.
  const talkTrigger = ref<TalkTrigger>(readStoredTalkTrigger())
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
  const greetingText = () => greetingFor(persona.value)
  const messages = ref<ChatMsg[]>([])
  const currentTurnSuggestions = ref<TurnSuggestions | null>(null)

  const recorder = useAudioRecorder()
  const player = useAudioPlayer()

  // Persist the gesture only. micMode is deliberately NOT persisted: a stored
  // 'text' value would strand users in typing mode after a reload.
  watch(talkTrigger, (value) => writeStoredTalkTrigger(value))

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
    console.log('[LIVE][tap] turn cancelled')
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
    console.warn('[LIVE] microphone stream ended — returning to idle')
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
          console.log('[LIVE][tap] 3s silence — warning shown')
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
    console.log(`[LIVE][debug] session=${sessionId || '-'} turn=${turnSeq} ${event} ${detail}`)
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
  let openLastVoiceAt = 0
  let openLastLogAt = 0
  // Barge-in debounce: require N consecutive loud chunks to trigger,
  // avoiding false triggers from speaker echo / transient noise.
  let interruptStreak = 0
  let interruptedThisTurn = false
  const INTERRUPT_MULT = 1.5
  const INTERRUPT_STREAK_NEEDED = 2 // ~160ms of loud voice

  // Max transcript chars kept for live subtitle (prevents unbounded growth).
  let lastSpeaker = ''

  const syncTranscript = () => {
    const last = messages.value[messages.value.length - 1]
    transcript.value = last ? last.text : ''
    lastSpeaker = last ? (last.role === 'user' ? 'user' : last.role === 'kai' ? 'kai' : '') : ''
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
    const msg: ChatMsg = { id: nextMsgId++, role: 'user', text: '', streaming: true, isVoice: true, hidden: true }
    pushCapped(msg)
    armEmptyVoiceSweeper(msg.id)
    syncTranscript()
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
    }
    syncTranscript()
  }

  // §7.7 reducer: incremental space-concat per bubble, speaker-change split,
  // same-speaker append, new bubble after finalize. Seamlessly updates voice bubble
  // with speech-to-text text when available.
  const appendChatMessage = (speaker: string, text: string) => {
    if (!text) return
    const role: 'kai' | 'user' = speaker === 'user' ? 'user' : 'kai'

    // When Kai responds, remove any untranscribed user voice note bubble
    if (role === 'kai') {
      dropEmptyVoicePlaceholders()
      for (const m of messages.value) {
        if (m.role === 'user' && !m.streaming && !m.correction && m.feedbackStatus === 'pending') {
          if (isMetaUtterance(m.text)) {
            m.feedbackStatus = 'not_applicable'
          } else {
            m.feedbackStatus = 'good'
          }
        }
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
        const sep = last.text && !last.text.endsWith(' ') ? ' ' : ''
        let combined = last.text + sep + text
        if (combined.length > MAX_BUBBLE_CHARS) combined = combined.slice(0, MAX_BUBBLE_CHARS)
        last.text = combined
      }
    } else {
      if (last && last.streaming) last.streaming = false
      const init = text.length > MAX_BUBBLE_CHARS ? text.slice(0, MAX_BUBBLE_CHARS) : text
      pushCapped({ id: nextMsgId++, role, text: init, streaming: true, feedbackStatus: role === 'user' ? 'pending' : undefined })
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

  // `interrupted` finalizes the cut-off Kai bubble in place (appends …).
  const finalizeInterruptedKai = () => {
    for (const m of messages.value) {
      if (m.role === 'kai' && m.streaming) {
        m.streaming = false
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
    !focusMsg.value ? '' : focusMsg.value.role === 'user' ? 'You' : focusMsg.value.role === 'kai' ? 'Kai' : 'System'
  )
  const focusText = computed(() => (focusMsg.value ? focusMsg.value.text : ''))

  // Manual-VAD turn start. turn_start is forwarded by the backend as Gemini's
  // activityStart, which is what defines a turn when auto-VAD is disabled.
  // Idempotent: a duplicate press must not open a second activity.
  const sendTurnStart = (reason: string) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return false
    if (activityOpen) {
      console.log(`[LIVE] Turn start (${reason}) skipped: activity already open`)
      debugLog('activityStart.ignored', `reason=${reason} already-open=${Date.now() - activitySinceAt}ms`)
      return false
    }
    // Allocate the id first: the frame must carry the same number the client
    // logs, so both sides agree on turn identity (DEBUGGING-STANDARDS TRC-3).
    turnSeq++
    ws.send(JSON.stringify({ type: 'turn_start', turn_id: turnSeq }))
    activityOpen = true
    activitySinceAt = Date.now()
    console.log(`[LIVE] Turn start (${reason}): turn_start -> activityStart`)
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
    console.log(`[LIVE] Turn cancelled (${reason}): turn_cancel -> activityEnd (response discarded)`)
    debugLog('turn_cancel', `reason=${reason} held=${held}ms`)
  }

  // Shared turn-end: trailing silence + turn_complete. The backend maps
  // turn_complete to Gemini's activityEnd (manual VAD; auto-VAD is disabled,
  // so audioStreamEnd is never sent). Must allocate a fresh buffer per send —
  // reusing the same ArrayBuffer across ws.send() is unreliable.
  const sendTurnEnd = (reason: string) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return
    finalizeUserVoiceTurn()
    // 3 separate 80ms silence chunks (1280 Int16 samples each).
    for (let i = 0; i < 3; i++) {
      ws.send(new Int16Array(1280).buffer as ArrayBuffer)
    }
    ws.send(JSON.stringify({ type: 'turn_complete', turn_id: turnSeq }))
    activityOpen = false
    const held = activitySinceAt ? Date.now() - activitySinceAt : 0
    resetActivityClock()
    lastTurnEndAt = Date.now()
    console.log(`[LIVE] Turn end (${reason}): trailing silence + turn_complete -> activityEnd`)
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
        console.log('[LIVE] AI response timeout (6s) — resetting isWaitingAi to idle')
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
      console.log(`[LIVE][${source}] barge-in detected (rms=${rms.toFixed(4)}). Stopping local playback, streaming mic...`)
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
      console.log('[LIVE] PTT pressed. Sending turn_start...')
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
        console.log('[LIVE] PTT pressed over Kai with Interrupt OFF — deferring turn_start')
      } else {
        sendTurnStart('ptt-press')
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
        console.log(`[LIVE] PTT released with no sustained voice (${pttChunkCount} chunks, ${pttVoicedCount} voiced, ${droppedChunkCount} dropped) — cancelling turn`)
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
      console.log(`[LIVE] PTT released after ~${pttChunkCount} audio chunks (${pttVoicedCount} voiced, ${droppedChunkCount} dropped while idle). Sending trailing silence + turn_complete (activityEnd)...`)
      tapWarning.value = false
      sendTurnEnd(reason)
    }
  })

  // Reset open-mic turn state when switching modes mid-call.
  // If an open-mic turn was active, end it explicitly so Gemini does not wait
  // forever for activityEnd (manual VAD: there is no audioStreamEnd fallback).
  watch(micMode, (newVal) => {
    if (openTurnActive && ws && ws.readyState === WebSocket.OPEN) {
      console.log('[LIVE] micMode switched mid-turn — ending open-mic turn explicitly')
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
    console.log(`[LIVE] micMode -> ${micMode.value}, open-mic turn state reset`)
  })

  // Switching Hold<->Tap mid-capture must end the turn cleanly, exactly like a
  // mode switch: the new gesture must not inherit an open microphone.
  watch(talkTrigger, (next, prev) => {
    if (next === prev) return
    if (isTalking.value) {
      // Drop isTalking and let the isTalking watcher send (if voice was
      // captured) or cancel — switching gesture must never discard speech.
      console.log(`[LIVE] talkTrigger -> ${next} while recording — ending turn`)
      isTalking.value = false
    } else {
      resetTapState()
    }
  })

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
        console.warn(
          '[LIVE] NUXT_PUBLIC_WS_URL is empty in production build. ' +
            'Falling back to same-origin /ws/live (or localhost:8080). ' +
            'Set NUXT_PUBLIC_WS_URL at build time for split deploys.'
        )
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

  const startCall = async (topic?: unknown) => {
    if (status.value !== 'idle' && status.value !== 'error') return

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
    resetInterruptState()
    status.value = 'connecting'
    statusMessage.value = 'Starting microphone & speaker...'
    errorMessage.value = ''
    // Live sessions start with a pristine conversation stream
    messages.value = []
    nextMsgId = 1
    syncTranscript()

    try {
      // 1. Initialize audio player context ON USER GESTURE (crucial for Chrome autoplay policy!)
      await player.initContext()

      // 2. Start audio recorder with intelligent noise gate
      await recorder.startRecording((pcmBuffer, rms) => {
        if (!ws || ws.readyState !== WebSocket.OPEN) {
          console.warn('[LIVE] dropping mic chunk: ws not open')
          return
        }

        // §7.6 text mode: recorder may stay running but every mic chunk is
        // gated/dropped. No turn_start/turn_complete, isTalking stays false
        // (forced by the isTalking watcher), barge-in disabled via tryBargeIn.
        // WS stays open for text_chunk + audio/transcript.
        if (micMode.value === 'text') {
          droppedChunkCount++
          if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
            console.log(`[LIVE] mic chunk gated (text mode, ${droppedChunkCount} dropped so far)`)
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
                  cancelTapTurn('Kai is speaking. Turn on Interrupt in Settings to talk over Kai')
                  return
                }
                if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
                  console.log('[LIVE] PTT blocked: interruption OFF and Kai is speaking')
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
              console.log(`[LIVE] PTT chunk #${pttChunkCount} (${pcmBuffer.byteLength} bytes, rms=${rms.toFixed(4)}) -> ws`)
            }
            ws.send(pcmBuffer)
          } else {
            droppedChunkCount++
            if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
              console.log(`[LIVE] mic chunk gated (PTT not held, ${droppedChunkCount} dropped so far)`)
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
              console.log('[LIVE][open-mic] gated: Kai speaking + interruption OFF')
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
              console.log(`[LIVE][open-mic] chunk #${openSentCount} (${pcmBuffer.byteLength}B, rms=${rms.toFixed(4)}) -> ws [interrupting]`)
            }
            ws.send(pcmBuffer)
            return
          }
          // Not loud enough to barge in -> treat as background.
          openGatedCount++
          if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
            console.log(`[LIVE][open-mic] gated (Kai speaking, rms=${rms.toFixed(4)} < ${(thresh * INTERRUPT_MULT).toFixed(4)})`)
          }
          return
        }

        // Kai is listening: normal voice gate.
        if (rms >= thresh) {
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
          openLastVoiceAt = now
          if (openSentCount <= 3 || Date.now() - openLastLogAt > 3000) {
            openLastLogAt = Date.now()
            console.log(`[LIVE][open-mic] chunk #${openSentCount} (${pcmBuffer.byteLength}B, rms=${rms.toFixed(4)}, thresh=${thresh}) -> ws`)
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
          console.log(`[LIVE][open-mic] silence 1.2s after ${openSentCount} chunks. Sending trailing silence + turn_complete...`)
          sendTurnEnd('open-mic-silence')
          openTurnActive = false
          openSentCount = 0
          openGatedCount = 0
          return
        }

        // Pure silence / background: gate it, log sparingly.
        openGatedCount++
        if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
          console.log(`[LIVE][open-mic] gated silence (rms=${rms.toFixed(4)} < ${thresh}, ${openGatedCount} gated)`)
        }
      }, handleStreamEnded)

      // 3. Connect WebSocket to Go backend with target language, level,
      // voice, persona + dynamic topic query params
      const params = new URLSearchParams({
        lang: targetLanguage.value,
        level: userLevel.value,
        voice: voice.value,
        persona: persona.value,
      })
      if (effectiveTopic) {
        params.set('topic', effectiveTopic)
      }
      const wsUrl = resolveWsUrl(params)
      console.log(`[LIVE] Connecting to ${wsUrl}`)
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
        resetInterruptState()
      }
      const handleFatalError = (message: string) => {
        cleanupMedia()
        isTalking.value = false
        if (ws) {
          const sock = ws
          ws = null
          try {
            sock.close()
          } catch {}
        }
        status.value = 'error'
        statusMessage.value = ''
        errorMessage.value = message
      }

      ws.onopen = () => {
        console.log('[LIVE] WebSocket connected to Go server')
        statusMessage.value = 'Connected to server, preparing Kai...'
      }

      ws.onmessage = (event) => {
        try {
          const msg = JSON.parse(event.data)

          switch (msg.type) {
            case 'status':
              // First status frame carries the server-minted session id.
              if (typeof msg.session_id === 'string' && msg.session_id) {
                sessionId = msg.session_id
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
                statusMessage.value = msg.message || 'Kai is listening...'
              } else if (msg.status === 'connecting') {
                status.value = 'connecting'
                statusMessage.value = msg.message || 'Connecting to Gemini Live...'
              } else if (msg.status === 'reconnecting') {
                // Transparent resume: the server reset the Gemini connection (~10 min).
                // Keep mic/speaker running, do not throw an error.
                status.value = 'reconnecting'
                statusMessage.value = msg.message || 'Reconnecting to Kai...'
                console.log('[LIVE] Gemini reconnecting (context preserved):', statusMessage.value)
              }
              break

            case 'audio':
              if (msg.data) {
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
                appendChatMessage(typeof msg.speaker === 'string' ? msg.speaker : '', msg.message)
              }
              break

            case 'learning_feedback': {
              // Shape only: the payload contains the learner's own words.
              console.log(
                `[LIVE] Received learning_feedback: status=${msg.status} errors=${Array.isArray(msg.errors) ? msg.errors.length : 0} suggestions=${Boolean(msg.suggestions)}`
              )
              if (msg.suggestions) {
                currentTurnSuggestions.value = msg.suggestions
              }
              let target: ChatMsg | undefined
              for (let i = messages.value.length - 1; i >= 0; i--) {
                const candidate = messages.value[i]
                // Skip already-corrected bubbles so a late/duplicate payload
                // cannot clobber an earlier correction or a 'good' verdict.
                if (candidate?.role === 'user' && !candidate.correction) {
                  target = candidate
                  break
                }
              }
              if (target) {
                const analysis = parseAndValidateAnalysis(msg, target.text)
                if (analysis) {
                  if (analysis.original && analysis.original.length > target.text.length) {
                    target.text = analysis.original
                  }
                  if (analysis.status === 'not_applicable') {
                    target.feedbackStatus = 'not_applicable'
                    delete target.correction
                    delete target.feedback
                  } else if (analysis.status === 'corrected' && analysis.errors.length > 0) {
                    target.analysis = analysis
                    target.correction = {
                      original: analysis.errors[0]?.span_original || msg.correction?.original || target.text,
                      replacement: analysis.errors[0]?.span_corrected || msg.correction?.replacement || analysis.corrected_full,
                      category: analysis.errors[0]?.category,
                    }
                    target.feedback = analysis.errors[0]?.rule || (typeof msg.feedback === 'string' ? msg.feedback : '')
                    target.feedbackStatus = 'corrected'
                    if (target.hidden) {
                      target.hidden = false
                    }
                    cancelEmptyVoiceSweeper()
                  } else if (analysis.status === 'correct') {
                    target.feedbackStatus = 'good'
                    delete target.correction
                    delete target.feedback
                  }
                } else {
                  console.warn('[LIVE] Discarded invalid analysis payload')
                }
              }
              // Often learning_feedback is sent at the very end of the AI turn.
              // If audio has already drained from playout, clear any lingering gap timer and active turn.
              if (!player.isPlaying.value && !aiGapTimer) {
                aiTurnActive.value = false
                expectingMoreChunks = false
              }
              break
            }

            case 'interrupted':
              console.log('[LIVE] AI was interrupted (server confirmed), stopping playback')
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
              break

            case 'turn_complete':
              console.log('[LIVE] AI turn complete')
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
              dropEmptyVoicePlaceholders()
              finalizeAllStreaming()
              for (const m of messages.value) {
                if (m.role === 'user' && !m.correction && m.feedbackStatus === 'pending') {
                  if (isMetaUtterance(m.text)) {
                    m.feedbackStatus = 'not_applicable'
                  } else {
                    m.feedbackStatus = 'good'
                  }
                }
              }
              resetInterruptState()
              break

            case 'error':
              console.error(
                `[LIVE] Server error: code=${msg.code ?? 'unknown'} session=${sessionId || '-'} chars=${typeof msg.message === 'string' ? msg.message.length : 0}`
              )
              handleFatalError(errorMessageFor(msg.code, msg.message))
              break
          }
        } catch (err) {
          console.error('[LIVE] Error parsing server message:', err)
        }
      }

      ws.onerror = (err) => {
        console.error('[LIVE] WebSocket error:', err)
        handleFatalError('Failed to connect to the Go backend. Check NUXT_PUBLIC_WS_URL.')
      }

      ws.onclose = () => {
        console.log('[LIVE] WebSocket connection closed')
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
    // Internal status is only idle/connecting/reconnecting/listening/error ('speaking'
    // exists solely on derived currentStatus), so check the real states.
        const wasActive = prev === 'connecting' || prev === 'reconnecting' || prev === 'listening'
        if (wasActive || sockWasOurs) {
          // Unexpected drop (not user hangup via endCall which nulls ws first).
          status.value = 'error'
          statusMessage.value = ''
          if (!errorMessage.value) {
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
      recorder.stopRecording()
      player.stopAll()
      player.close()
      if (ws) {
        try { ws.close() } catch (_) {}
        ws = null
      }
      isTalking.value = false
      status.value = 'error'
      statusMessage.value = ''
      errorMessage.value = msg
    }
  }

  const endCall = () => {
    isTalking.value = false
    status.value = 'idle'
    statusMessage.value = ''
    messages.value = []
    syncTranscript()
    errorMessage.value = ''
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
    resetInterruptState()

    if (ws) {
      // Prevent onclose from overriding our intentional idle state.
      const sock = ws
      ws = null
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
      console.log('[LIVE][tap] muted mid-turn — ending turn')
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
        console.log('[LIVE] AI text response timeout (6s) — resetting isWaitingAi to idle')
        isWaitingAi.value = false
        clearWaitingAiTimer()
      }
    }, 6000)
    const capped = trimmed.length > MAX_BUBBLE_CHARS ? trimmed.slice(0, MAX_BUBBLE_CHARS) : trimmed
    pushCapped({ id: nextMsgId++, role: 'user', text: capped, streaming: false, feedbackStatus: 'pending' })
    syncTranscript()
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(
        JSON.stringify({
          type: 'text_chunk',
          data: { text: trimmed },
        })
      )
    }
  }

  return {
    status: currentStatus,
    conversationState,
    rawStatus: status,
    statusMessage,
    errorMessage,
    transcript,
    targetLanguage,
    userLevel,
    persona,
    voice,
    selectedTopic,
    micMode,
    talkTrigger,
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

