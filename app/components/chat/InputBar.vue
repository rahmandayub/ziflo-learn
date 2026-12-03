<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, toRef } from 'vue'
import { useLiveSession, type MicMode, type TalkTrigger, type ConversationState } from '~/composables/useLiveSession'
import { useScreenState, type ScreenState } from '~/composables/useScreenState'

const props = withDefaults(
  defineProps<{
    micMode: MicMode
    conversationState?: ConversationState | string
    screenState?: ScreenState | string
    isTalking: boolean
    isMuted?: boolean
    displayedVolume: number
    aiVolume?: number
    disabled?: boolean
    // Gesture for push_to_talk. 'hold' keeps the original captions verbatim.
    talkTrigger?: TalkTrigger
    // Tap mode only: whether tapping while Kai speaks is allowed to barge in.
    allowInterruption?: boolean
    // Tap mode only: "Still there?" warning after 3s of silence.
    tapWarning?: boolean
    // Tap mode only: transient message (cancel / recording cap / mic lost).
    notice?: string
    // Live Notes trigger (keyboard composer only): correction count + whether
    // any correction is still unopened. Voice mode keeps its own pill row.
    notesCount?: number
    hasUnseenNotes?: boolean
  }>(),
  {
    disabled: false,
    isMuted: false,
    displayedVolume: 0,
    aiVolume: 0,
    conversationState: 'listening',
    screenState: '',
    talkTrigger: 'hold',
    allowInterruption: true,
    tapWarning: false,
    notice: '',
    notesCount: 0,
    hasUnseenNotes: false,
  }
)

const emit = defineEmits<{
  (e: 'send-text', text: string): void
  (e: 'toggle-mute'): void
  (e: 'press-talk'): void
  (e: 'release-talk'): void
  (e: 'update:micMode', mode: MicMode): void
  (e: 'open-notes'): void
}>()

// Composer notes badge, capped like the saved badge.
const notesBadgeText = computed(() => ((props.notesCount ?? 0) > 9 ? '9+' : String(props.notesCount ?? 0)))
const notesButtonLabel = computed(() => {
  const n = props.notesCount ?? 0
  const base = n > 0 ? `Open Live Notes, ${n} items` : 'Open Live Notes'
  return (props.hasUnseenNotes ?? false) ? `${base}, new corrections` : base
})

const { toggleSettings } = useLiveSession()

const draft = ref('')
const isKeyboardMode = computed(() => props.micMode === 'text')

// Touch device ergonomics: detect touch / coarse pointer to show "Tap to talk"
const isTouchDevice = ref(false)
let mediaQueryList: MediaQueryList | null = null
let mediaQueryHandler: ((e: MediaQueryListEvent) => void) | null = null

onMounted(() => {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    mediaQueryList = window.matchMedia('(pointer: coarse), (hover: none)')
    isTouchDevice.value = mediaQueryList.matches
    mediaQueryHandler = (e: MediaQueryListEvent) => {
      isTouchDevice.value = e.matches
    }
    if (mediaQueryList.addEventListener) {
      mediaQueryList.addEventListener('change', mediaQueryHandler)
    }
  }
})

onUnmounted(() => {
  if (mediaQueryList && mediaQueryHandler && mediaQueryList.removeEventListener) {
    mediaQueryList.removeEventListener('change', mediaQueryHandler)
  }
})

// Text mode has no mic button or waveform, so it needs its own state line:
// otherwise typing goes blind while Kai speaks or thinks. Empty (but
// height-reserved) when idle so the footer never jumps.
const textModeStatus = computed(() => {
  if (isAiSpeaking.value) return 'Tutor is speaking…'
  if (isThinking.value) return 'Thinking…'
  return ''
})

const toggleKeyboardMode = () => {
  if (isKeyboardMode.value) {
    emit('update:micMode', 'push_to_talk')
  } else {
    emit('update:micMode', 'text')
    setTimeout(() => {
      document.getElementById('messageInput')?.focus()
    }, 50)
  }
}

const send = () => {
  if (props.disabled) return
  const text = draft.value.trim()
  if (!text) return
  emit('send-text', text)
  draft.value = ''
  // Collapse the composer back to one row after sending.
  const el = typeof document !== 'undefined' ? document.getElementById('messageInput') : null
  if (el instanceof HTMLTextAreaElement) el.style.height = 'auto'
}

// LLM-style autogrow: the composer expands with the draft (up to ~5 rows)
// instead of squeezing a scrolling single line.
const onDraftInput = (e: Event) => {
  const el = e.target
  if (!(el instanceof HTMLTextAreaElement)) return
  el.style.height = 'auto'
  el.style.height = `${Math.min(el.scrollHeight, 132)}px`
}

// Reactive audio volume based on active speaker
const activeAudioVolume = computed(() => {
  if (props.conversationState === 'ai_speaking') {
    return props.aiVolume || 0
  }
  if (props.conversationState === 'listening' && (props.isTalking || props.micMode === 'open_mic')) {
    return props.displayedVolume || 0
  }
  return 0
})

const isListening = computed(() => {
  if (screenStateResolved.value === 'recording') return true
  // waveform semantic marker retained for open-mic continuous listening
  // waveform audio-bar
  return props.conversationState === 'listening' && props.micMode === 'open_mic'
})

const rippleScaleMultiplier = computed(() => {
  const vol = activeAudioVolume.value
  return Math.min(1 + vol * 1.2, 1.35)
})

// Single source of truth: derive from screenState when provided, else fallback
// mirroring useScreenState (waiting-for-user is idle, never recording).
// screenState: idle | recording | processing | speaking | feedback (legacy alias of idle)
const screenStateResolved = computed<ScreenState | string>(() => {
  if (props.screenState) return props.screenState
  if (props.isTalking && props.conversationState === 'listening') return 'recording'
  if (props.conversationState === 'thinking') return 'processing'
  if (props.conversationState === 'ai_speaking') return 'speaking'
  return 'idle'
})

const isAiSpeaking = computed(() => screenStateResolved.value === 'speaking')
const isThinking = computed(() => screenStateResolved.value === 'processing')
const isRecordingState = computed(() => screenStateResolved.value === 'recording')

const micButtonLabel = computed(() => {
  if (isAiSpeaking.value) return 'Tutor is speaking…'
  if (props.isMuted) return 'Microphone muted'
  // Tap mode: one tap starts, one tap sends. Captions never say "hold".
  if (props.micMode === 'push_to_talk' && props.talkTrigger === 'tap') {
    if (props.isTalking) return props.tapWarning ? 'Still there? Tap to send' : 'Tap to send'
    if (isThinking.value) return 'Processing…'
    return 'Tap to talk'
  }
  // PTT is hold-to-talk: a tap alone never sends (pressTalk needs sustained
  // voice), so never promise "tap to talk".
  if (props.micMode === 'push_to_talk') {
    if (props.isTalking) return 'Release to send'
    if (isThinking.value) return 'Processing…'
    return isTouchDevice.value ? 'Hold mic to talk' : 'Hold Space to talk'
  }
  if (isThinking.value) return 'Thinking…'
  return 'Listening…'
})

// Tap mode with interruption off must not accept a tap while Kai speaks —
// the store would cancel it anyway, but the button should not invite it.
const isTapBlockedByKai = computed(
  () =>
    props.talkTrigger === 'tap' &&
    props.allowInterruption === false &&
    isAiSpeaking.value
)

// Hold mode keeps today's rule (mic inert while Kai speaks). Tap mode only
// disables when the user has turned interruption off — otherwise the tap is
// the barge-in gesture and must stay clickable.
const isMicDisabled = computed(() =>
  props.micMode === 'push_to_talk' && props.talkTrigger === 'tap'
    ? props.disabled || isTapBlockedByKai.value
    : props.disabled || isAiSpeaking.value
)
</script>

<template>
  <div class="w-full flex flex-col items-center justify-center select-none pt-2 pb-[max(1rem,env(safe-area-inset-bottom))]">
    <!-- Voice-First Mode: keyboard + settings within one button-width gap of mic -->
    <div v-if="!isKeyboardMode" class="w-full max-w-[700px] mx-auto flex items-center justify-center gap-3 px-4">
      <!-- Left: Keyboard Button with small label -->
      <div class="flex flex-col items-center gap-1">
        <button
          id="switchKeyboardBtn"
          type="button"
          class="w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
          aria-label="Switch to typing"
          title="Type instead of speaking"
          @click="toggleKeyboardMode"
        >
          <svg
            class="w-5 h-5 stroke-[2]"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <rect width="20" height="16" x="2" y="4" rx="2" />
            <path d="M6 8h.01M10 8h.01M14 8h.01M18 8h.01M8 12h.01M12 12h.01M16 12h.01M7 16h10" />
          </svg>
        </button>
        <span class="text-xs text-ink-muted font-medium">Type</span>
      </div>

      <!-- Center: Mic Button with organic circular water ripples (reactive audio-bar / waveform visualization) -->
      <div class="flex flex-col items-center justify-center">
        <div class="relative flex items-center justify-center">
          <!-- Organic circular water ripples on listening -->
          <div
            v-if="isListening"
            class="absolute inset-0 flex items-center justify-center pointer-events-none"
            aria-hidden="true"
          >
            <span
              class="absolute rounded-full border border-coral/40 bg-coral/10 water-ripple-ring animate-water-ripple"
              :style="{
                width: '100%',
                height: '100%',
                animationDelay: '0s',
                transform: `scale(${rippleScaleMultiplier})`,
              }"
            ></span>
            <span
              class="absolute rounded-full border border-coral/30 bg-coral/5 water-ripple-ring animate-water-ripple"
              :style="{
                width: '100%',
                height: '100%',
                animationDelay: '0.6s',
                transform: `scale(${rippleScaleMultiplier})`,
              }"
            ></span>
            <span
              class="absolute rounded-full border border-coral/20 bg-coral/[0.02] water-ripple-ring animate-water-ripple"
              :style="{
                width: '100%',
                height: '100%',
                animationDelay: '1.2s',
                transform: `scale(${rippleScaleMultiplier})`,
              }"
            ></span>
          </div>

          <!-- Micro-pulse breathing halo during thinking/processing -->
          <div
            v-if="isThinking"
            class="absolute -inset-2.5 sm:-inset-3 rounded-full border-2 border-amber-400/60 bg-amber-400/10 pointer-events-none micro-pulse-ring animate-micro-pulse"
            aria-hidden="true"
          ></div>

          <!-- AI Speaking subtle pulse ring -->
          <div
            v-if="isAiSpeaking"
            class="absolute -inset-2 sm:-inset-2.5 rounded-full border-2 border-sky-400/40 pointer-events-none animate-pulse"
            aria-hidden="true"
          ></div>

          <!-- Tap mode: gentle amber ring after 3s of silence ("Still there?").
               Purely decorative; reduced-motion users get the static ring. -->
          <div
            v-if="tapWarning && isRecordingState"
            id="tapSilenceWarningRing"
            class="absolute -inset-2.5 sm:-inset-3 rounded-full border-2 border-amber-400/70 bg-amber-300/10 pointer-events-none animate-tap-warning"
            aria-hidden="true"
          ></div>

          <button
            id="micBtn"
            type="button"
            class="w-20 h-20 sm:w-[88px] sm:h-[88px] rounded-full flex items-center justify-center transition-all transform cursor-pointer focus:outline-none focus:ring-4 select-none relative z-10"
            :class="[
              isAiSpeaking
                ? 'bg-surface-soft border-2 border-border text-ink-muted shadow-xs hover:bg-surface focus:ring-sky-200'
                : isThinking
                ? 'bg-amber-500 text-white shadow-lg shadow-amber-500/25 ring-4 ring-amber-400/40 micro-pulse-button'
                : 'bg-coral hover:bg-[#ff5538] active:scale-95 text-white shadow-lg shadow-coral/30 focus:ring-coral/30',
              props.isTalking ? 'ring-4 ring-coral/40 scale-105' : ''
            ]"
            :disabled="isMicDisabled"
            :aria-label="micButtonLabel"
            :title="micButtonLabel"
            :aria-pressed="isRecordingState ? 'true' : 'false'"
            @pointerdown="emit('press-talk')"
            @pointerup="emit('release-talk')"
            @pointerleave="emit('release-talk')"
            @keydown.space.prevent="emit('press-talk')"
            @keyup.space.prevent="emit('release-talk')"
            @keydown.enter.prevent="emit('press-talk')"
            @keyup.enter.prevent="emit('release-talk')"
          >
            <!-- Recording: pulsing ring + stop square; idle: solid orange mic; processing: dimmed mic -->
            <svg
              v-if="!isAiSpeaking && isRecordingState"
              class="w-8 h-8 sm:w-9 sm:h-9 text-white fill-current"
              viewBox="0 0 24 24"
              aria-hidden="true"
            >
              <rect x="6" y="6" width="12" height="12" rx="2.5" />
            </svg>
            <svg
              v-else-if="!isAiSpeaking"
              class="w-9 h-9 sm:w-10 sm:h-10 text-white stroke-[2] transition-transform"
              :class="isThinking ? 'scale-95 opacity-90' : ''"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
              <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
              <line x1="12" x2="12" y1="19" y2="22"></line>
            </svg>

            <!-- Speaker / Sound icon when Kai is speaking -->
            <svg
              v-else
              class="w-9 h-9 sm:w-10 sm:h-10 text-ink/70 stroke-[2]"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon>
              <path d="M15.54 8.46a5 5 0 0 1 0 7.07"></path>
              <path d="M19.07 4.93a10 10 0 0 1 0 14.14"></path>
            </svg>
          </button>
        </div>

        <!-- Helper Text & Status label conveying state by text -->
        <div class="flex items-center gap-1.5 mt-3.5 tracking-normal">
          <span
            v-if="isThinking"
            class="flex items-center space-x-1.5 text-amber-600 font-semibold text-xs sm:text-sm animate-pulse"
          >
            <span class="w-1.5 h-1.5 rounded-full bg-amber-500"></span>
            <span>Thinking…</span>
          </span>
          <p
            v-else
            id="micCaption"
            class="text-xs sm:text-sm font-semibold transition-colors"
            :class="[
              isAiSpeaking ? 'text-sky-700' : 'text-ink/80',
              tapWarning && isRecordingState ? 'text-amber-700' : '',
            ]"
          >
            {{ micButtonLabel }}
          </p>
        </div>

        <!-- Tap mode transient notice (cancel / recording cap / mic lost) -->
        <p
          v-if="notice"
          id="micNotice"
          class="mt-1.5 max-w-[280px] text-center text-xs font-medium text-ink-muted"
          role="status"
          aria-live="polite"
        >
          {{ notice }}
        </p>
      </div>

      <!-- Right: Settings with small label -->
      <div class="flex flex-col items-center gap-1">
        <button
          id="bottomSettingsBtn"
          type="button"
          class="w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
          aria-label="Conversation settings"
          title="Conversation settings"
          @click="toggleSettings"
        >
        <svg
          class="w-5 h-5 stroke-[2]"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path
            d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"
          ></path>
          <circle cx="12" cy="12" r="3"></circle>
        </svg>
        </button>
        <span class="text-xs text-ink-muted font-medium">Settings</span>
      </div>
    </div>

    <!-- Text Input Mode: LLM-style composer. One rounded box holds the
         draft area plus its toolbar (Talk + Settings left, Send right), so
         the footer reads like a chat-app composer and Live Notes keeps its
         own band underneath instead of flanking the field. -->
    <div v-else class="w-full max-w-[700px] mx-auto flex flex-col items-center px-4">
      <p
        id="textModeStatus"
        class="min-h-[20px] text-xs sm:text-sm font-semibold transition-colors"
        :class="isAiSpeaking ? 'text-sky-700' : isThinking ? 'text-amber-600' : 'text-transparent'"
        role="status"
        aria-live="polite"
      >
        {{ textModeStatus }}
      </p>
      <div class="w-full rounded-[26px] border border-border bg-white shadow-2xs transition focus-within:ring-2 focus-within:ring-coral/30 focus-within:border-coral px-2 pt-2 pb-1.5">
        <textarea
          id="messageInput"
          v-model="draft"
          rows="1"
          placeholder="Type your response here..."
          class="w-full min-w-0 bg-transparent px-3 pt-1.5 pb-1 text-sm text-ink placeholder-ink-muted resize-none overflow-y-auto max-h-[132px] focus:outline-none"
          @input="onDraftInput"
          @keydown.enter.exact.prevent="send"
        />
        <div class="flex items-center justify-between px-1 pt-1">
          <div class="flex items-center gap-1">
            <button
              type="button"
              class="w-10 h-10 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
              title="Switch back to voice"
              aria-label="Switch back to voice"
              @click="toggleKeyboardMode"
            >
              <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
                <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
                <line x1="12" x2="12" y1="19" y2="22"></line>
              </svg>
            </button>
            <button
              id="textSettingsBtn"
              type="button"
              class="w-10 h-10 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
              aria-label="Conversation settings"
              title="Conversation settings"
              @click="toggleSettings"
            >
              <svg
                class="w-5 h-5 stroke-[2]"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path
                  d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"
                ></path>
                <circle cx="12" cy="12" r="3"></circle>
              </svg>
            </button>
            <!-- Live Notes trigger (mobile, keyboard composer only): the
                 standalone pill below the footer is voice-mode only, so the
                 composer carries its own entry with the same count signal. -->
            <button
              id="composerNotesBtn"
              type="button"
              class="xl:hidden relative w-10 h-10 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
              :class="props.hasUnseenNotes ? 'ring-2 ring-coral/50' : ''"
              :aria-label="notesButtonLabel"
              title="Live Notes"
              @click="emit('open-notes')"
            >
              <svg class="w-5 h-5 stroke-[2] shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"></path>
                <path d="m15 5 4 4"></path>
              </svg>
              <span
                v-if="(props.notesCount ?? 0) > 0"
                class="absolute -top-1 -right-1 min-w-[20px] h-5 px-1 rounded-full bg-coral text-white text-xs font-bold inline-flex items-center justify-center pointer-events-none"
                aria-hidden="true"
              >
                {{ notesBadgeText }}
              </span>
            </button>
          </div>
          <button
            id="sendBtn"
            type="button"
            class="shrink-0 w-10 h-10 rounded-full bg-coral hover:bg-[#ff5538] text-white flex items-center justify-center transition shadow-xs cursor-pointer disabled:opacity-40 focus:outline-none focus:ring-2 focus:ring-coral/40"
            :disabled="!draft.trim() || props.disabled"
            aria-label="Send message"
            @click="send"
          >
            <svg class="w-4 h-4 ml-0.5 stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <path d="m22 2-7 20-4-9-9-4Z"></path>
              <path d="M22 2 11 13"></path>
            </svg>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
@keyframes water-ripple {
  0% {
    transform: scale(0.95);
    opacity: 0.6;
  }
  50% {
    opacity: 0.3;
  }
  100% {
    transform: scale(1.65);
    opacity: 0;
  }
}

.animate-water-ripple {
  animation: water-ripple 2s cubic-bezier(0, 0.2, 0.8, 1) infinite;
}

/* Tap-mode "Still there?" ring: slow, gentle, no colour flash. */
@keyframes tap-warning {
  0%, 100% {
    opacity: 0.55;
    transform: scale(1);
  }
  50% {
    opacity: 1;
    transform: scale(1.04);
  }
}

.animate-tap-warning {
  animation: tap-warning 1.6s ease-in-out infinite;
}

@keyframes micro-pulse {
  0%, 100% {
    transform: scale(1);
    opacity: 0.5;
  }
  50% {
    transform: scale(1.08);
    opacity: 0.9;
  }
}

.animate-micro-pulse {
  animation: micro-pulse 1.8s ease-in-out infinite;
}

.micro-pulse-button {
  animation: button-breathe 1.8s ease-in-out infinite;
}

@keyframes button-breathe {
  0%, 100% {
    transform: scale(1);
  }
  50% {
    transform: scale(1.03);
  }
}

@media (prefers-reduced-motion: reduce) {
  .animate-water-ripple,
  .animate-micro-pulse,
  .micro-pulse-button,
  .animate-tap-warning,
  .animate-pulse {
    animation: none !important;
  }
}
</style>
