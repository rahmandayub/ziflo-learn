<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import WelcomeView from './WelcomeView.vue'
import ChatStream from './ChatStream.vue'
import InputBar from './InputBar.vue'
import DesktopSidePanel from './DesktopSidePanel.vue'
import SavedCorrectionsList from './SavedCorrectionsList.vue'
import HelpSuggestionsBar from './HelpSuggestionsBar.vue'
import ErrorState from './ErrorState.vue'
import { useLiveSession } from '~/composables/useLiveSession'
import { useAuth } from '~/composables/useAuth'
import { useHelpSuggestions } from '~/composables/useHelpSuggestions'
import { useScreenState } from '~/composables/useScreenState'
import { useOnlineStatus } from '~/composables/useOnlineStatus'
import { useSavedCorrections } from '~/composables/useSavedCorrections'
import { t } from '~/utils/i18n'
import { info, warn } from '~/utils/logger'

const props = withDefaults(defineProps<{ persona?: string }>(), { persona: 'Maya' })

const emit = defineEmits<{
  (e: 'open-saved'): void
}>()

// Task 1 names used verbatim.
// Note: mic mode / interrupt / mute are live-controlled from SettingsPopover
// (app.vue); ChatPage only reads micMode/isMuted for volume + PTT guards.
// Settings entry points (WelcomeView row, footer gears) call the shared store
// directly via native listeners, so ChatPage has no settings wiring at all.
const { messages, currentTurnSuggestions, status, conversationState, statusMessage, errorMessage, callBlocked, loginRequired, isTalking, isMuted, userVolume, aiVolume, micMode, talkTrigger, tapWarning, notice, allowInterruption, sendText, startCall, endCall, targetLanguage, userLevel } =
  useLiveSession()

const auth = useAuth()

// A 401 pre-flight (or any expired session) must surface the login screen,
// never a WS error card. The live session cannot own auth state, so it raises
// a signal and the auth gate reacts here.
watch(loginRequired, (required) => {
  if (required) auth.requireLogin()
})

watch(
  () => [auth.state.value, auth.preferences.value] as const,
  ([authState, prefs]) => {
    if (authState !== 'ready' || !prefs) return
    if (typeof prefs.target_language === 'string' && prefs.target_language) {
      targetLanguage.value = prefs.target_language
    }
    if (typeof prefs.level === 'string' && prefs.level) {
      userLevel.value = prefs.level
    }
  },
  { immediate: true }
)

const { isOnline } = useOnlineStatus()

// Stable per-error correlation id for the Details disclosure (support triage).
// Minted once when status flips to error, not per render.
const errorId = ref('')
watch(status, (s) => {
  if (s === 'error' && !errorId.value) {
    errorId.value = `ws-${Date.now().toString(36)}`
    warn('error.shown', { error_id: errorId.value })
  }
  if (s !== 'error' && s !== 'idle') errorId.value = ''
})

const isRetrying = computed(() => status.value === 'connecting' || status.value === 'reconnecting')

const startIfReady = (topic?: string) => {
  if (auth.state.value !== 'ready') return
  startCall(topic)
}

const onRetry = () => {
  if (isRetrying.value) return
  if (!isOnline.value) {
    info('error.retry_offline', { error_id: errorId.value || undefined })
    return
  }
  info('error.retry_clicked', { error_id: errorId.value || undefined })
  startIfReady()
}

const onBackToStart = () => {
  endCall()
}

// Auto-reconnect once when the browser comes back online after a
// connectivity-driven error. Debounced to avoid double startCall on flapping.
let onlineRetryAt = 0
watch(isOnline, (online) => {
  if (!online) return
  if (status.value !== 'error') return
  const now = Date.now()
  if (now - onlineRetryAt < 1000) return
  onlineRetryAt = now
  info('error.auto_retry', { error_id: errorId.value || undefined })
  startIfReady()
})

const {
  currentStage,
  currentSuggestions,
  isHelpVisible,
  hintWindowOpen,
  isRequesting,
  tryWithoutHelp,
  activeSuggestionToRead,
  triggerHelpManually,
  advanceStage,
  selectSuggestionToRead,
  dismissHelp,
  toggleTryWithoutHelp,
  playSuggestionAudio,
  hintsRemaining,
  hintsExhausted,
} = useHelpSuggestions({
  status,
  conversationState,
  userLevel,
  messages,
  turnSuggestions: currentTurnSuggestions,
  isMuted,
  isTalking,
})

// Welcome-view topic choice is forwarded to startCall so the backend builds
// a topic-aware prompt. No arg (avatar tap / Surprise me) = surprise mode;
// retry reuses the stored topic inside startCall.
const onStart = (topic?: string) => {
  startIfReady(topic)
}

const { screenState } = useScreenState({ status, conversationState, isTalking, persona: props.persona })

// The Hint entry belongs to the learner's turn: while Kai is still thinking or
// speaking there is nothing to answer yet, so no hint affordance is mounted.
const tutorTalking = computed(
  () => conversationState.value === 'ai_speaking' || conversationState.value === 'thinking'
)
const showMobileNotes = ref(false)
type SheetStop = 'peek' | 'half' | 'full'
type UnifiedView = 'notes' | 'saved'
const sheetStop = ref<SheetStop>('half')
const unifiedView = ref<UnifiedView>('notes')
const sheetDragY = ref(0)
const sheetDragging = ref(false)
const sheetCloseBtn = ref<HTMLButtonElement | null>(null)
const sheetTriggerBtn = ref<HTMLButtonElement | null>(null)
const sheetTitleId = ref('unified-notes')
const { items: savedItems, remove: removeSaved } = useSavedCorrections()
const savedCount = computed(() => savedItems.value.length)
const isDesktop = () => typeof window !== 'undefined' && window.matchMedia('(min-width: 1280px)').matches

// Hint sheet: twin of the notes sheet (<xl only). Minimal pill in the live
// view; the full suggestions live here. Mutually exclusive with notes.
const showHintSheet = ref(false)
const hintStop = ref<SheetStop>('half')
const hintDragY = ref(0)
const hintDragging = ref(false)
const hintCloseBtn = ref<HTMLButtonElement | null>(null)

let hintDragStartY: number | null = null
let hintDragLastY: number | null = null
let hintDragStartTime = 0

const onHintDragStart = (e: TouchEvent) => {
  const t = e.touches[0]
  hintDragStartY = t ? t.clientY : null
  hintDragLastY = hintDragStartY
  hintDragStartTime = Date.now()
  hintDragging.value = true
  hintDragY.value = 0
}
const onHintDragMove = (e: TouchEvent) => {
  if (hintDragStartY === null) return
  const t = e.touches[0]
  if (!t) return
  hintDragLastY = t.clientY
  // Down-only follow: the sheet never lifts off the bottom edge while the
  // finger moves. Raw upward travel is read on release via hintDragLastY.
  hintDragY.value = Math.max(0, Math.min(600, t.clientY - hintDragStartY))
}
// Time-based flick velocity (px/s): one decisive gesture closes from any
// stop instead of stepping full → half → peek → close one stop per drag.
const hintVelocity = () => {
  const dt = Math.max(1, Date.now() - hintDragStartTime)
  return ((hintDragLastY ?? hintDragStartY ?? 0) - (hintDragStartY ?? 0)) / (dt / 1000)
}
const snapHintSheet = () => {
  if (!hintDragging.value) return
  hintDragging.value = false
  const dy = hintDragY.value
  // Raw travel (up is negative): dy is clamped to >= 0 for the follow, so
  // upward gestures must be read from the raw last position instead.
  const raw = (hintDragLastY ?? hintDragStartY ?? 0) - (hintDragStartY ?? 0)
  const velocity = hintVelocity()
  hintDragY.value = 0
  hintDragStartY = null
  hintDragLastY = null
  hintDragStartTime = 0
  // Decisive down: close from any stop in one drag.
  if (dy > 140 || (dy > 40 && velocity > 500)) {
    closeHintSheet()
    return
  }
  // Decisive up: expand toward full from any stop in one drag.
  if (raw < -140 || (raw < -40 && velocity < -500)) {
    hintStop.value = 'full'
    return
  }
  if (Math.abs(raw) < 24 && Math.abs(dy) < 24) return
  if (hintStop.value === 'peek' && dy > 80) {
    closeHintSheet()
  } else if (hintStop.value === 'peek' && raw < -80) {
    hintStop.value = 'half'
  } else if (hintStop.value === 'half' && raw < -80) {
    hintStop.value = 'full'
  } else if (hintStop.value === 'full' && dy > 80) {
    hintStop.value = 'half'
  }
}

const hintBackdropOpacity = computed(() => (hintStop.value === 'peek' ? 0 : 1))
const hintMaxHeight = computed(() =>
  hintStop.value === 'full' ? 'max-h-[85dvh]' : hintStop.value === 'half' ? 'max-h-[50dvh]' : 'max-h-[112px]'
)

// Count of notes turns for the mobile sheet header / trigger badge.
// Same predicate as the panel's sessionCorrections (DesktopSidePanel):
// a correction, an enhancement placeholder, or enhancement alternatives.
const mobileNotesCount = computed(
  () =>
    messages.value.filter(
      (m) =>
        m.role === 'user' &&
        (m.correction ||
          (m.analysis && m.analysis.status === 'corrected') ||
          m.enhancementPending ||
          (m.enhancement && m.enhancement.alternatives.length > 0)) &&
        !m.hidden
    ).length
)

const openHintSheet = (stop: SheetStop = 'half') => {
  // One sheet at a time: the hint sheet replaces the unified sheet.
  showMobileNotes.value = false
  hintStop.value = stop
  showHintSheet.value = true
}

const closeHintSheet = () => {
  showHintSheet.value = false
}

const openUnifiedSheet = (view: UnifiedView = 'notes', stop: SheetStop = 'half') => {
  // The sheet is the deep-dive; the hint is the quick suggestion. Opening the
  // sheet only covers the hint (backdrop + fixed panel), it does not spend it:
  // dismissing here left the learner with the ask-for-hint pill after closing
  // Live Notes, instead of the hint they were reading.
  showHintSheet.value = false
  unifiedView.value = view
  sheetStop.value = stop
  showMobileNotes.value = true
  // Everything on screen is now seen.
  seenNotesCount.value = mobileNotesCount.value
}

const openMobileNotes = (stop: SheetStop = 'half') => {
  openUnifiedSheet('notes', stop)
}

const openSavedSheet = (stop: SheetStop = 'half') => {
  openUnifiedSheet('saved', stop)
}

const closeMobileNotes = () => {
  showMobileNotes.value = false
}

// Corrections the learner has not opened the sheet for yet.
const seenNotesCount = ref(0)
const hasUnseenNotes = computed(() => mobileNotesCount.value > seenNotesCount.value)

// Lock background scroll while the sheet is open past peek; never leak it
// on unmount or route change. Opening moves focus into the dialog (the
// close button); closing returns it to the trigger that opened it.
watch([showMobileNotes, sheetStop], ([open, stop]) => {
  if (typeof document === 'undefined') return
  if (!showHintSheet.value) document.body.style.overflow = open && stop !== 'peek' ? 'hidden' : ''
  if (open) {
    sheetTitleId.value = unifiedView.value === 'saved' ? 'unified-saved' : 'unified-notes'
    nextTick(() => sheetCloseBtn.value?.focus())
  } else if (!showHintSheet.value) {
    nextTick(() => sheetTriggerBtn.value?.focus())
  }
})

// Switching views moves the title id; keep focus on the sheet close button
// so the screen reader announces the new title via aria-labelledby.
watch(unifiedView, (view) => {
  if (!showMobileNotes.value) return
  sheetTitleId.value = view === 'saved' ? 'unified-saved' : 'unified-notes'
  nextTick(() => sheetCloseBtn.value?.focus())
})

watch([showHintSheet, hintStop], ([open, stop]) => {
  if (typeof document === 'undefined') return
  if (!showMobileNotes.value) document.body.style.overflow = open && stop !== 'peek' ? 'hidden' : ''
  if (open) {
    nextTick(() => hintCloseBtn.value?.focus())
  } else if (!showMobileNotes.value) {
    nextTick(() => sheetTriggerBtn.value?.focus())
  }
})

// --- Drag sheet gestures in both directions -----------------------------------
// A decisive down flick closes from any stop in one drag (no more
// full → half → peek → close stepping). A decisive up flick expands to
// full. Small wobbles settle back to the current stop.
let sheetDragStartY: number | null = null
let sheetDragLastY: number | null = null
let sheetDragStartTime = 0

const onSheetDragStart = (e: TouchEvent) => {
  const t = e.touches[0]
  sheetDragStartY = t ? t.clientY : null
  sheetDragLastY = sheetDragStartY
  sheetDragStartTime = Date.now()
  sheetDragging.value = true
  sheetDragY.value = 0
}
const onSheetDragMove = (e: TouchEvent) => {
  if (sheetDragStartY === null) return
  const t = e.touches[0]
  if (!t) return
  sheetDragLastY = t.clientY
  // Down-only follow: the sheet never lifts off the bottom edge while the
  // finger moves. Raw upward travel is read on release via sheetDragLastY.
  sheetDragY.value = Math.max(0, Math.min(600, t.clientY - sheetDragStartY))
}
const sheetVelocity = () => {
  const dt = Math.max(1, Date.now() - sheetDragStartTime)
  return ((sheetDragLastY ?? sheetDragStartY ?? 0) - (sheetDragStartY ?? 0)) / (dt / 1000)
}
const snapSheet = () => {
  if (!sheetDragging.value) return
  sheetDragging.value = false
  const dy = sheetDragY.value
  // Raw travel (up is negative): dy is clamped to >= 0 for the follow, so
  // upward gestures must be read from the raw last position instead.
  const raw = (sheetDragLastY ?? sheetDragStartY ?? 0) - (sheetDragStartY ?? 0)
  const velocity = sheetVelocity()
  sheetDragY.value = 0
  sheetDragStartY = null
  sheetDragLastY = null
  sheetDragStartTime = 0
  // Decisive down: close from any stop in one drag.
  if (dy > 140 || (dy > 40 && velocity > 500)) {
    closeMobileNotes()
    return
  }
  // Decisive up: expand to full from any stop in one drag.
  if (raw < -140 || (raw < -40 && velocity < -500)) {
    sheetStop.value = 'full'
    return
  }
  if (Math.abs(raw) < 24 && Math.abs(dy) < 24) return
  // Medium drags nudge one stop in the drag direction; peek down closes.
  if (sheetStop.value === 'peek' && dy > 80) {
    closeMobileNotes()
  } else if (sheetStop.value === 'peek' && raw < -80) {
    sheetStop.value = 'half'
  } else if (sheetStop.value === 'half' && raw < -80) {
    sheetStop.value = 'full'
  } else if (sheetStop.value === 'full' && dy > 80) {
    sheetStop.value = 'half'
  }
}

// Fraction 0 (peek) → 1 (half+) drives the backdrop fade. Full shares the
// half backdrop so reading stays focused.
const sheetBackdropOpacity = computed(() => (sheetStop.value === 'peek' ? 0 : 1))
const sheetMaxHeight = computed(() =>
  sheetStop.value === 'full' ? 'max-h-[85dvh]' : sheetStop.value === 'half' ? 'max-h-[50dvh]' : 'max-h-[112px]'
)

// ESC closes whichever sheet is open. Registered once; guarded by the refs.
const onSheetKeyDown = (e: KeyboardEvent) => {
  if (e.key !== 'Escape') return
  if (!showMobileNotes.value && !showHintSheet.value) return
  e.stopPropagation()
  if (showHintSheet.value) closeHintSheet()
  else closeMobileNotes()
}

const isInitialWelcome = computed(() => status.value === 'idle' && messages.value.length === 0)
// Cross-highlight: clicking corrected text in a bubble focuses the matching
// notes card, and hovering either one highlights the other. Both directions
// share one turn id so the two areas always point at the same correction.
const highlightId = ref<number | null>(null)
const hoveredTurnId = ref<number | null>(null)

const onSeekCorrection = (id: number) => {
  highlightId.value = id
  // On mobile the notes live in a bottom sheet; open it so the seek has a
  // visible destination instead of scrolling to a card that is not mounted.
  if (typeof window !== 'undefined' && !window.matchMedia('(min-width: 1280px)').matches) {
    openMobileNotes('full')
  }
  if (typeof document === 'undefined') return
  nextTick(() => {
    const el = document.getElementById(`panel-${id}`) || document.getElementById(`msg-${id}`)
    if (!el) return
    const reduced = typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
    el.scrollIntoView({ behavior: reduced ? 'auto' : 'smooth', block: 'center' })
    el.focus?.({ preventScroll: true })
  })
}

const onHoverCorrection = (id: number | null) => {
  hoveredTurnId.value = id
}

// Single volume source for footer/focus visuals.
// Text mode forces 0; speaking forces 0 for mic waveform (DESIGN.md §5:
// "Do not use the user's mic waveform to imply that Kai is speaking").
// PTT idle/muted follows 0. Otherwise follows userVolume.
const displayedVolume = computed(() => {
  if (micMode.value === 'text') return 0
  if (status.value === 'speaking') return 0
  if (isMuted.value) return 0
  if (micMode.value === 'push_to_talk' && !isTalking.value) return 0
  return userVolume.value
})

// Push-to-talk press/release. Owned here so the later Focus task can
// reuse them via props/emits. Text mode never talks (store also forces
// isTalking false + gates chunks, §7.6); release is unconditional so a
// mode-switch mid-hold cannot leave isTalking stuck true. Idle/error never
// keys the mic (ws===null): footer stays visible but inert, Start CTA is
// the entry point.
// Tap mode: one tap toggles capture. A second toggle inside the debounce
// window is dropped so a stray double-tap cannot open the mic twice.
const TAP_TOGGLE_DEBOUNCE_MS = 250
let lastToggleAt = 0

const pressTalk = () => {
  if (status.value === 'idle' || status.value === 'error') return
  if (!isOnline.value) return
  if (micMode.value === 'text') return
  if (talkTrigger.value === 'tap') {
    const now = Date.now()
    if (now - lastToggleAt < TAP_TOGGLE_DEBOUNCE_MS) return
    lastToggleAt = now
    isTalking.value = !isTalking.value
    return
  }
  isTalking.value = true
}

// Hold mode releases; tap mode stops only on a deliberate tap. A pointerup
// immediately after pointerdown is therefore a no-op in tap mode.
const releaseTalk = () => {
  if (talkTrigger.value === 'tap') return
  isTalking.value = false
}

// Idle/error/offline guard for text sends: InputBar is disabled there, this
// is the backstop so no optimistic bubble fires with ws===null.
const onSendText = (text: string) => {
  if (status.value === 'idle' || status.value === 'error') return
  if (!isOnline.value) return
  sendText(text)
}

const isTextEntryTarget = (t: EventTarget | null) => {
  if (!(t instanceof HTMLElement)) return false
  const tag = (t.tagName || '').toUpperCase()
  if (tag === 'INPUT' || tag === 'TEXTAREA' || (t as HTMLElement).isContentEditable === true) return true
  return false
}

// Kept for text-entry guard. Space is locked to open-mic: even with a Hint
// button focused, Space opens the mic (Enter still activates the button).
const isTypingTarget = isTextEntryTarget

const isInteractiveFocused = () => {
  const el = document.activeElement
  if (!(el instanceof HTMLElement)) return false
  if (el.id === 'micBtn') return false
  const tag = (el.tagName || '').toUpperCase()
  return tag === 'BUTTON' || tag === 'SELECT' || tag === 'A' || tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable === true
}

// Mic-permission guidance: MediaDevices errors are cryptic; point users at the fix.
const isMicDenied = computed(() => {
  const m = (errorMessage.value || '').toLowerCase()
  return m.includes('denied') || m.includes('permission') || m.includes('notallowed') || m.includes('microphone')
})

// Space keydown/up: PTT only, never while typing in the input
// (Space-in-input is a no-op) so typing spaces never keys the mic.
// Space is locked to open-mic: a focused Hint/button never steals it
// (Enter still activates buttons for keyboard access).
const onKeyDown = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (micMode.value !== 'push_to_talk') return
  if (isTextEntryTarget(e.target)) return
  if (e.repeat) return
  e.preventDefault()
  e.stopPropagation()
  pressTalk()
}

const onKeyUp = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (micMode.value !== 'push_to_talk') return
  if (isTextEntryTarget(e.target)) return
  // Prevent the focused button's Space-click so mic-on never advances Hint.
  e.preventDefault()
  e.stopPropagation()
  // Tap mode: keyup must not stop the capture (that would make Space behave
  // like hold mode again). The next press toggles it off.
  releaseTalk()
}

// Pointer released off-button during a HOLD must never leave a stuck turn.
// Tap mode is excluded: pointerup lands right after pointerdown on the very
// tap that started capture, so treating it as a release would cancel every
// tap immediately. In tap mode the deliberate second tap is the only stop.
const onGlobalPointerRelease = () => {
  if (talkTrigger.value === 'tap') return
  if (isTalking.value) releaseTalk()
}

// Blur / tab-hide must never leave the mic open in EITHER mode. In tap mode
// the user may not come back to tap stop, so end the turn: the isTalking
// watcher then sends when speech was captured, or cancels cleanly.
const onBlurStop = () => {
  if (!isTalking.value) return
  isTalking.value = false
}

// Mobile Safari does not reliably fire window blur on tab switch; visibility
// is the dependable signal.
const onVisibilityChange = () => {
  if (typeof document === 'undefined') return
  if (document.visibilityState === 'hidden') onBlurStop()
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('keydown', onSheetKeyDown)
  window.addEventListener('pointerup', onGlobalPointerRelease)
  window.addEventListener('mouseup', onGlobalPointerRelease)
  window.addEventListener('blur', onBlurStop)
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('keydown', onSheetKeyDown)
  window.removeEventListener('pointerup', onGlobalPointerRelease)
  window.removeEventListener('mouseup', onGlobalPointerRelease)
  window.removeEventListener('blur', onBlurStop)
  document.removeEventListener('visibilitychange', onVisibilityChange)
  // Never leave the background scroll locked if unmounted with sheet open.
  if (typeof document !== 'undefined') document.body.style.overflow = ''
  // Never leave a stuck PTT turn if unmounted mid-hold.
  isTalking.value = false
})

// Reused by the later Focus task via props/emits.
defineExpose({ displayedVolume, pressTalk, releaseTalk, openSavedSheet, openUnifiedSheet })
</script>

<template>
  <main
    class="w-full flex-1 min-h-0 flex flex-col overflow-hidden overscroll-none h-full"
  >
    <div
      v-if="auth.notice.value"
      role="status"
      class="w-full shrink-0 mx-auto max-w-[720px] px-4 sm:px-6 pt-2"
    >
      <div class="w-full px-4 py-3 rounded-xl bg-surface border border-border text-ink text-xs flex items-center gap-2.5 shadow-2xs">
        <p class="flex-1 leading-relaxed">{{ auth.notice.value }}</p>
        <button
          type="button"
          class="shrink-0 text-coral hover:text-ink text-base font-bold px-1 focus:outline-none focus:ring-2 focus:ring-coral/40 rounded-full"
          :aria-label="t('auth.dismissNotice')"
          @click="auth.clearNotice()"
        >
          ×
        </button>
      </div>
    </div>

    <!-- Specific call refusals (live call / quota) are a notice, not the
         generic error card. Visible on the welcome screen and in-call. -->
    <div
      v-if="callBlocked"
      role="status"
      class="w-full shrink-0 mx-auto max-w-[720px] px-4 sm:px-6 pt-2"
    >
      <div class="w-full px-4 py-3 rounded-xl bg-surface border border-border text-ink text-xs leading-relaxed shadow-2xs">
        {{ callBlocked }}
      </div>
    </div>

    <!-- Offline at startup: full takeover, history not yet started -->
    <ErrorState
      v-if="isInitialWelcome && !isOnline"
      variant="offline"
      @primary="onRetry"
    >
      <template #extra>
        <p class="text-xs text-ink-muted">{{ t('error.offline.retryHint') }}</p>
      </template>
    </ErrorState>

    <!-- Initial Welcome State: zero chat UI until user starts -->
    <WelcomeView
      v-if="isInitialWelcome"
      v-show="isOnline"
      v-model:target-language="targetLanguage"
      v-model:user-level="userLevel"
      :persona="props.persona"
      @start="onStart"
    />

    <!-- Active Chat Interface -->
    <template v-if="!isInitialWelcome">
      <!-- Non-blocking offline banner: history preserved, auto-retry on online -->
      <div
        v-if="!isOnline"
        role="alert"
        class="w-full shrink-0 mx-auto max-w-[720px] px-4 sm:px-6 pt-2"
      >
        <div class="w-full px-4 py-3 rounded-xl bg-surface border border-border text-ink text-xs flex items-center gap-2.5 shadow-2xs">
          <span class="w-2 h-2 rounded-full bg-coral animate-pulse shrink-0" aria-hidden="true"></span>
          <p class="font-semibold flex-1">{{ t('error.offline.banner') }}</p>
          <button
            type="button"
            class="shrink-0 px-3 py-1.5 min-h-[36px] rounded-full bg-surface border border-border text-xs font-semibold text-ink hover:bg-surface-soft transition-colors focus:outline-none focus:ring-2 focus:ring-coral/40"
            @click="onRetry"
          >
            {{ t('error.retry') }}
          </button>
        </div>
      </div>

      <div class="flex-1 flex overflow-hidden w-full h-full relative">
        <!-- Main Chat column: balanced center ~700px, re-centers when panel hidden -->
        <div class="chat-column flex-1 flex flex-col min-w-0 max-w-[720px] mx-auto px-4 sm:px-6 pt-2 pb-0 overflow-hidden w-full h-full">
          <ChatStream
            :messages="messages"
            :persona="props.persona"
            :status="status"
            :screen-state="screenState"
            :hint-open="isHelpVisible"
            :highlight-id="hoveredTurnId ?? highlightId"
            @seek-correction="onSeekCorrection"
            @hover-correction="onHoverCorrection"
          />

          <div v-if="status === 'error'" class="w-full flex flex-col items-center gap-3 py-3">
            <ErrorState
              variant="server"
              compact
              :detail="errorMessage || undefined"
              :error-id="errorId || undefined"
              :primary-loading="isRetrying"
              :primary-disabled="isRetrying"
              :secondary-label="t('error.backToStart')"
              @primary="onRetry"
              @secondary="onBackToStart"
            >
              <template #extra>
                <p v-if="isMicDenied" class="mt-1.5 text-xs text-rose-600">
                  Microphone access was blocked. Allow mic access in your browser's site settings, then try again.
                </p>
              </template>
            </ErrorState>
            <!-- Stable hook for tests: keeps retry discoverable -->
            <span id="retryCallBtn" class="hidden" aria-hidden="true"></span>
          </div>

          <!-- Scaffolded Help Suggestions Bar: stays mounted while recording so the hint never collapses when the mic opens. It only exists once the turn's hint window has opened and Kai is done talking: no Hint entry before the first hint. -->
          <HelpSuggestionsBar
            mode="pill"
            v-if="status !== 'idle' && status !== 'error' && isOnline && hintWindowOpen && !tutorTalking"
            :suggestions="currentSuggestions"
            :stage="currentStage"
            :is-visible="isHelpVisible"
            :is-requesting="isRequesting"
            :user-level="userLevel"
            :try-without-help="tryWithoutHelp"
            :active-read-text="activeSuggestionToRead"
            :screen-state="screenState"
            :hints-remaining="hintsRemaining"
            :hints-exhausted="hintsExhausted"
            @select-suggestion="selectSuggestionToRead"
            @advance-stage="advanceStage"
            @dismiss="dismissHelp"
            @toggle-try-without-help="toggleTryWithoutHelp"
            @play-audio="playSuggestionAudio"
            @manual-trigger="triggerHelpManually"
            @open-sheet="openHintSheet()"
          />

          <!-- Mobile Hint sheet (<xl): twin of the Live Notes sheet. The pill
               above is the only live hint view; the full suggestions live here. -->
          <div
            v-if="showHintSheet"
            class="xl:hidden fixed inset-0 z-30 bg-ink/40 hint-backdrop transition-opacity duration-300"
            :class="hintBackdropOpacity === 0 ? 'opacity-0 pointer-events-none' : 'opacity-100'"
            aria-hidden="true"
            @click="closeHintSheet()"
          ></div>
          <div
            v-if="showHintSheet"
            class="hint-sheet-panel xl:hidden fixed inset-x-0 bottom-0 z-40 flex flex-col overflow-hidden rounded-t-3xl border border-border bg-canvas shadow-2xl pb-[max(0.75rem,env(safe-area-inset-bottom))]"
            :class="[hintMaxHeight, hintDragging ? 'transition-none' : 'transition-transform duration-[280ms] ease-[cubic-bezier(.32,.72,.35,1)]']"
            :style="hintDragging && hintDragY > 0 ? { transform: `translateY(${hintDragY}px)` } : {}"
            role="dialog"
            aria-modal="true"
            aria-label="Hint bottom sheet"
          >
            <div
              class="shrink-0 pt-2.5 pb-1 flex justify-center touch-none grabber cursor-grab active:cursor-grabbing"
              aria-hidden="true"
              @touchstart="onHintDragStart"
              @touchmove="onHintDragMove"
              @touchend="snapHintSheet"
              @touchcancel="snapHintSheet"
            >
              <span class="h-1.5 w-12 rounded-full bg-border"></span>
            </div>
            <div
              class="shrink-0 px-4 pb-2 pt-1 flex items-center justify-between border-b border-border/60"
              @touchstart="onHintDragStart"
              @touchmove="onHintDragMove"
              @touchend="snapHintSheet"
              @touchcancel="snapHintSheet"
            >
              <button
                type="button"
                class="flex items-center gap-1.5 min-w-0 text-xs font-bold uppercase tracking-wider text-ink focus:outline-none focus:ring-2 focus:ring-coral/40 rounded"
                :aria-label="hintStop === 'full' ? 'Minimize Hint, stage ' + currentStage + ' of 3' : 'Expand Hint, stage ' + currentStage + ' of 3'"
                @touchstart.stop
                @touchend.stop
                @click.stop="hintStop = hintStop === 'full' ? 'half' : hintStop === 'half' ? 'peek' : 'half'"
              >
                <span aria-hidden="true">💡</span>
                <span class="shrink-0">Hint ({{ currentStage }}/3)</span>
                <span class="flex items-center gap-1" aria-hidden="true">
                  <span
                    v-for="dot in 3"
                    :key="'hdot-' + dot"
                    class="w-2 h-2 rounded-full"
                    :class="dot <= currentStage ? 'bg-coral' : 'bg-border'"
                  ></span>
                </span>
              </button>
              <button
                ref="hintCloseBtn"
                type="button"
                class="w-11 h-11 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition focus:outline-none focus:ring-2 focus:ring-coral/40"
                aria-label="Close Hint"
                @touchstart.stop
                @touchend.stop
                @click.stop="closeHintSheet()"
              >
                <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                  <line x1="18" y1="6" x2="6" y2="18"></line>
                  <line x1="6" y1="6" x2="18" y2="18"></line>
                </svg>
              </button>
            </div>
            <div class="flex-1 min-h-0 overflow-y-auto overscroll-contain px-4 py-3">
              <HelpSuggestionsBar
                mode="detail"
                v-if="status !== 'idle' && status !== 'error' && isOnline"
                :suggestions="currentSuggestions"
                :stage="currentStage"
                :is-visible="isHelpVisible"
                :is-requesting="isRequesting"
                :user-level="userLevel"
                :try-without-help="tryWithoutHelp"
                :active-read-text="activeSuggestionToRead"
                :screen-state="screenState"
                :hints-remaining="hintsRemaining"
                :hints-exhausted="hintsExhausted"
                @select-suggestion="selectSuggestionToRead"
                @advance-stage="advanceStage"
                @dismiss="dismissHelp"
                @toggle-try-without-help="toggleTryWithoutHelp"
                    @play-audio="playSuggestionAudio"
                @manual-trigger="triggerHelpManually"
                @open-sheet="openHintSheet()"
              />
            </div>
          </div>

          <!-- Voice-First Bottom Controls Footer -->
          <footer class="w-full shrink-0 bg-canvas pt-1 pb-4 max-w-[700px] mx-auto">
            <InputBar
              v-model:mic-mode="micMode"
              :conversation-state="conversationState"
              :screen-state="screenState"
              :is-talking="isTalking"
              :is-muted="isMuted"
              :displayed-volume="displayedVolume"
              :ai-volume="aiVolume"
              :talk-trigger="talkTrigger"
              :allow-interruption="allowInterruption"
              :tap-warning="tapWarning"
              :notice="notice"
              :disabled="status === 'idle' || status === 'error' || !isOnline"
              :notes-count="mobileNotesCount"
              :has-unseen-notes="hasUnseenNotes"
              @press-talk="pressTalk"
              @release-talk="releaseTalk"
              @send-text="onSendText"
              @open-notes="showMobileNotes ? closeMobileNotes() : openMobileNotes()"
            />
            <!-- Mobile Live Notes entry (voice-mode footer only, <xl): the
                 keyboard composer carries its own notes button, so this pill
                 would only steal bubble height there. -->
            <div v-if="micMode !== 'text'" class="xl:hidden flex justify-center pt-2">
              <button
                ref="sheetTriggerBtn"
                type="button"
                class="relative text-xs font-semibold text-ink-muted hover:text-ink px-3 py-1.5 min-h-[44px] rounded-full border border-border bg-white shadow-2xs focus:outline-none focus:ring-2 focus:ring-coral/40"
                :aria-expanded="showMobileNotes ? 'true' : 'false'"
                aria-label="Open Live Notes bottom sheet"
                @click="showMobileNotes ? closeMobileNotes() : openMobileNotes()"
              >
                <span class="inline-flex items-center gap-1.5">
                  📝 Live Notes ({{ mobileNotesCount }})
                  <span
                    v-if="hasUnseenNotes"
                    class="w-2 h-2 rounded-full bg-coral"
                    aria-hidden="true"
                  ></span>
                </span>
              </button>
            </div>
          </footer>
        </div>

        <!-- Desktop Side Panel: collapsible >=1200px, chat re-centers when hidden -->
        <div class="notes-column hidden xl:flex shrink-0 h-full overflow-hidden">
          <DesktopSidePanel
            :messages="messages"
            :screen-state="screenState"
            :highlight-id="highlightId"
            :hovered-turn-id="hoveredTurnId"
            @open-saved="emit('open-saved')"
            @hover-correction="onHoverCorrection"
          />
        </div>
        <!-- Mobile unified sheet (<xl): Notes + Saved share one bottom sheet.
             Bookmark toggles the view (no tab bar); each view owns its title,
             count, and back affordance. One drag closes from any stop. -->
        <div
          v-if="showMobileNotes"
          class="xl:hidden fixed inset-0 z-30 bg-ink/40 backdrop transition-opacity duration-300"
          :class="sheetBackdropOpacity === 0 ? 'opacity-0 pointer-events-none' : 'opacity-100'"
          aria-hidden="true"
          @click="closeMobileNotes()"
        ></div>
        <div
          v-if="showMobileNotes"
          class="unified-sheet-panel sheet-panel xl:hidden fixed inset-x-0 bottom-0 z-40 flex flex-col overflow-hidden rounded-t-3xl border border-border bg-canvas shadow-2xl pb-[max(0.75rem,env(safe-area-inset-bottom))]"
          :class="[sheetMaxHeight, sheetDragging ? 'transition-none' : 'transition-transform duration-[280ms] ease-[cubic-bezier(.32,.72,.35,1)]']"
          :style="sheetDragging && sheetDragY > 0 ? { transform: `translateY(${sheetDragY}px)` } : {}"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="sheetTitleId"
        >
          <div
            class="shrink-0 pt-2.5 pb-1 flex justify-center touch-none grabber cursor-grab active:cursor-grabbing"
            aria-hidden="true"
            @touchstart="onSheetDragStart"
            @touchmove="onSheetDragMove"
            @touchend="snapSheet"
            @touchcancel="snapSheet"
          >
            <span class="h-1.5 w-12 rounded-full bg-border"></span>
          </div>
          <div
            class="shrink-0 px-4 pb-2 pt-1 flex items-center justify-between border-b border-border/60"
            @touchstart="onSheetDragStart"
            @touchmove="onSheetDragMove"
            @touchend="snapSheet"
            @touchcancel="snapSheet"
          >
            <!-- Notes view title -->
            <h2
              v-if="unifiedView === 'notes'"
              :id="sheetTitleId"
              class="text-xs font-bold uppercase tracking-wider text-ink"
            >
              <button
                type="button"
                class="focus:outline-none focus:ring-2 focus:ring-coral/40 rounded"
                :aria-label="sheetStop === 'full' ? 'Minimize Live Notes' : 'Expand Live Notes'"
                @touchstart.stop
                @touchend.stop
                @click.stop="sheetStop = sheetStop === 'full' ? 'half' : sheetStop === 'half' ? 'peek' : 'half'"
              >
                📝 Live Notes ({{ mobileNotesCount }})
              </button>
            </h2>
            <!-- Saved view title + explicit back (bookmark toggles, back is explicit) -->
            <div v-else class="flex items-center gap-1 min-w-0">
              <button
                type="button"
                class="w-11 h-11 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition focus:outline-none focus:ring-2 focus:ring-coral/40 shrink-0"
                title="Back to Live Notes"
                aria-label="Back to Live Notes"
                @touchstart.stop
                @touchend.stop
                @click.stop="unifiedView = 'notes'"
              >
                <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                  <path d="m15 18-6-6 6-6" stroke-linecap="round" stroke-linejoin="round"/>
                </svg>
              </button>
              <h2 :id="sheetTitleId" class="text-xs font-bold uppercase tracking-wider text-ink truncate">
                🔖 Saved ({{ savedCount }})
              </h2>
            </div>
            <div class="flex items-center gap-1 shrink-0">
              <button
                type="button"
                class="w-11 h-11 rounded-full hover:bg-black/5 flex items-center justify-center transition focus:outline-none focus:ring-2 focus:ring-coral/40"
                :class="unifiedView === 'saved' ? 'text-coral' : 'text-ink-muted hover:text-ink'"
                :title="unifiedView === 'saved' ? 'Back to Live Notes' : 'Open Saved Corrections'"
                :aria-label="unifiedView === 'saved' ? 'Back to Live Notes' : 'Open Saved Corrections'"
                :aria-pressed="unifiedView === 'saved' ? 'true' : 'false'"
                @touchstart.stop
                @touchend.stop
                @click.stop="unifiedView = unifiedView === 'saved' ? 'notes' : 'saved'"
              >
                <svg
                  class="w-4 h-4 stroke-[2]"
                  :class="unifiedView === 'saved' ? 'fill-coral' : 'fill-none'"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
                </svg>
              </button>
              <button
                ref="sheetCloseBtn"
                type="button"
                class="w-11 h-11 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition focus:outline-none focus:ring-2 focus:ring-coral/40"
                :aria-label="unifiedView === 'saved' ? 'Close Saved Corrections' : 'Close Live Notes'"
                @touchstart.stop
                @touchend.stop
                @click.stop="closeMobileNotes()"
              >
              <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                <line x1="18" y1="6" x2="6" y2="18"></line>
                <line x1="6" y1="6" x2="18" y2="18"></line>
              </svg>
            </button>
            </div>
          </div>
          <!-- Unified body: notes view holds the correction cards, saved view
               reuses the shared list. The wrapper owns the scroll so the last
               card's Why? row is never covered. -->
          <div class="flex-1 min-h-0 overflow-y-auto overscroll-contain">
            <DesktopSidePanel
              v-if="unifiedView === 'notes'"
              :messages="messages"
              :screen-state="screenState"
              :highlight-id="highlightId"
              :hovered-turn-id="hoveredTurnId"
              force-visible
              hide-header
              @open-saved="unifiedView = 'saved'"
              @hover-correction="onHoverCorrection"
            />
            <SavedCorrectionsList
              v-else
              @remove="removeSaved($event)"
            />
          </div>
        </div>
      </div>
    </template>
  </main>
</template>

<style scoped>
/* Wide screens: the chat column and the notes panel are one working surface,
   so the empty gutter between them is trimmed rather than left as dead space.
   The panel keeps its own padding, so nothing is cramped. */
@media (min-width: 1280px) {
  .notes-column {
    margin-left: -1rem;
  }
}

/* Very wide screens: let the conversation breathe wider instead of leaving a
   large void on either side. */
@media (min-width: 1920px) {
  .chat-column {
    max-width: 860px;
  }
}

/* Reduced motion: sheet snaps instantly, no spring. */
@media (prefers-reduced-motion: reduce) {
  .sheet-panel {
    transition: none !important;
  }
}
</style>
