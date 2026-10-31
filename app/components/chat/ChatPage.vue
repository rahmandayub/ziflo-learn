<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import WelcomeView from './WelcomeView.vue'
import ChatStream from './ChatStream.vue'
import InputBar from './InputBar.vue'
import DesktopSidePanel from './DesktopSidePanel.vue'
import HelpSuggestionsBar from './HelpSuggestionsBar.vue'
import { useLiveSession } from '~/composables/useLiveSession'
import { useHelpSuggestions } from '~/composables/useHelpSuggestions'

const props = withDefaults(defineProps<{ persona?: string }>(), { persona: 'Kai' })

const emit = defineEmits<{
  (e: 'open-saved'): void
}>()

// Task 1 names used verbatim.
// Note: mic mode / interrupt / mute are live-controlled from SettingsPopover
// (app.vue); ChatPage only reads micMode/isMuted for volume + PTT guards.
// Settings entry points (WelcomeView row, footer gears) call the shared store
// directly via native listeners, so ChatPage has no settings wiring at all.
const { messages, currentTurnSuggestions, status, conversationState, statusMessage, errorMessage, isTalking, isMuted, userVolume, aiVolume, micMode, sendText, startCall, targetLanguage, userLevel } =
  useLiveSession()

const {
  currentStage,
  currentSuggestions,
  isHelpVisible,
  isRequesting,
  tryWithoutHelp,
  activeSuggestionToRead,
  activeSuggestionTranslation,
  showIndonesian,
  triggerHelpManually,
  advanceStage,
  selectSuggestionToRead,
  dismissHelp,
  toggleTryWithoutHelp,
  playSuggestionAudio,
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
  startCall(topic)
}

const isInitialWelcome = computed(() => status.value === 'idle' && messages.value.length === 0)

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
const pressTalk = () => {
  if (status.value === 'idle' || status.value === 'error') return
  if (micMode.value === 'text') return
  isTalking.value = true
}

const releaseTalk = () => {
  isTalking.value = false
}

// Idle/error guard for text sends: InputBar is disabled there, this is the
// backstop so no optimistic bubble fires with ws===null.
const onSendText = (text: string) => {
  if (status.value === 'idle' || status.value === 'error') return
  sendText(text)
}

const isTypingTarget = (t: EventTarget | null) => {
  if (!(t instanceof HTMLElement)) return false
  const el = t
  if (el.id === 'micBtn') return false
  const tag = (el.tagName || '').toUpperCase()
  if (tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable === true) return true
  // Space on buttons/selects/links activates the control — never hijack it for PTT.
  if (tag === 'BUTTON' || tag === 'SELECT' || tag === 'A' || el.getAttribute('role') === 'button') return true
  return false
}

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
// Also never hijacks Space on focused buttons/selects/links.
const onKeyDown = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (micMode.value !== 'push_to_talk') return
  if (isTypingTarget(e.target)) return
  if (isInteractiveFocused()) return
  if (e.repeat) return
  e.preventDefault()
  pressTalk()
}

const onKeyUp = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (!isTypingTarget(e.target)) e.preventDefault()
  releaseTalk()
}

// Global release backstop: pointer released off-button, or window blurred
// mid-hold, must never leave a stuck PTT turn.
const onGlobalRelease = () => {
  if (isTalking.value) releaseTalk()
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('pointerup', onGlobalRelease)
  window.addEventListener('mouseup', onGlobalRelease)
  window.addEventListener('blur', onGlobalRelease)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('pointerup', onGlobalRelease)
  window.removeEventListener('mouseup', onGlobalRelease)
  window.removeEventListener('blur', onGlobalRelease)
  // Never leave a stuck PTT turn if unmounted mid-hold.
  isTalking.value = false
})

// Reused by the later Focus task via props/emits.
defineExpose({ displayedVolume, pressTalk, releaseTalk })
</script>

<template>
  <main
    class="w-full flex-1 flex flex-col overflow-hidden h-full"
  >
    <!-- Initial Welcome State: zero chat UI until user starts -->
    <WelcomeView
      v-if="isInitialWelcome"
      v-model:target-language="targetLanguage"
      v-model:user-level="userLevel"
      :persona="props.persona"
      @start="onStart"
    />

    <!-- Active Chat Interface -->
    <template v-if="!isInitialWelcome">
      <div class="flex-1 flex overflow-hidden w-full h-full relative">
        <!-- Main Chat column (centered in available space with spacing to panel) -->
        <div class="flex-1 flex flex-col min-w-0 max-w-4xl mx-auto px-4 sm:px-6 pt-2 pb-0 overflow-hidden w-full h-full xl:pr-6">
          <ChatStream :messages="messages" :persona="props.persona" :status="status" />

          <div
            v-if="status === 'error'"
            class="w-full flex flex-col items-center gap-3 py-3"
          >
            <div
              class="w-full p-4 rounded-xl bg-rose-50 border border-rose-200 text-rose-700 text-xs flex items-start gap-2.5"
              role="alert"
            >
              <svg class="w-4 h-4 mt-0.5 shrink-0" fill="currentColor" viewBox="0 0 20 20">
                <path fill-rule="evenodd" d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-7 4a1 1 0 11-2 0 1 1 0 012 0zm-1-9a1 1 0 00-1 1v4a1 1 0 102 0V6a1 1 0 00-1-1z" clip-rule="evenodd" />
              </svg>
              <div class="leading-relaxed">
                <p class="font-semibold mb-0.5">Connection Failed</p>
                <p>{{ errorMessage || 'Something went wrong starting the call.' }}</p>
                <p v-if="isMicDenied" class="mt-1.5 text-rose-600">
                  Microphone access was blocked. Allow mic access in your browser's site settings, then try again.
                </p>
              </div>
            </div>
            <button
              id="retryCallBtn"
              type="button"
              class="px-6 py-3 rounded-full bg-emerald-600 hover:bg-emerald-500 text-white font-medium text-sm flex items-center gap-2 shadow-xl shadow-emerald-900/40 hover:scale-105 active:scale-95 transition-all"
              @click="() => startCall()"
            >
              Try Again
            </button>
          </div>

          <!-- Scaffolded Help Suggestions Bar (Priority 6) -->
          <HelpSuggestionsBar
            v-if="status !== 'idle' && status !== 'error'"
            :suggestions="currentSuggestions"
            :stage="currentStage"
            :is-visible="isHelpVisible"
            :is-requesting="isRequesting"
            :user-level="userLevel"
            :try-without-help="tryWithoutHelp"
            :active-read-text="activeSuggestionToRead"
            :active-read-translation="activeSuggestionTranslation"
            :show-indonesian="showIndonesian"
            @select-suggestion="selectSuggestionToRead"
            @advance-stage="advanceStage"
            @dismiss="dismissHelp"
            @toggle-try-without-help="toggleTryWithoutHelp"
            @toggle-indonesian="showIndonesian = !showIndonesian"
            @play-audio="playSuggestionAudio"
            @manual-trigger="triggerHelpManually"
          />

          <!-- Voice-First Bottom Controls Footer -->
          <footer class="w-full shrink-0 bg-canvas pt-1 pb-4">
            <InputBar
              v-model:mic-mode="micMode"
              :conversation-state="conversationState"
              :is-talking="isTalking"
              :is-muted="isMuted"
              :displayed-volume="displayedVolume"
              :ai-volume="aiVolume"
              :disabled="status === 'idle' || status === 'error'"
              @press-talk="pressTalk"
              @release-talk="releaseTalk"
              @send-text="onSendText"
            />
          </footer>
        </div>

        <!-- Desktop Side Panel: Collapsible on wide screens >=1200px (Priority 6.3) -->
        <DesktopSidePanel
          :messages="messages"
          @open-saved="emit('open-saved')"
        />
      </div>
    </template>
  </main>
</template>
