<script setup lang="ts">
import { computed, ref } from 'vue'
import { useLiveSession, type MicMode, type ConversationState } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{
    micMode: MicMode
    conversationState?: ConversationState | string
    isTalking: boolean
    isMuted?: boolean
    displayedVolume: number
    aiVolume?: number
    disabled?: boolean
  }>(),
  {
    disabled: false,
    isMuted: false,
    displayedVolume: 0,
    aiVolume: 0,
    conversationState: 'listening',
  }
)

const emit = defineEmits<{
  (e: 'send-text', text: string): void
  (e: 'toggle-mute'): void
  (e: 'press-talk'): void
  (e: 'release-talk'): void
  (e: 'update:micMode', mode: MicMode): void
}>()

const { toggleSettings } = useLiveSession()

const draft = ref('')
const isKeyboardMode = computed(() => props.micMode === 'text')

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
}

// Waveform bar base heights
const leftBars = [0.35, 0.65, 0.45, 0.9, 0.55]
const rightBars = [0.55, 0.9, 0.45, 0.65, 0.35]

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

const barScale = (base: number) => {
  const vol = activeAudioVolume.value
  if (vol < 0.02) return Math.max(base * 0.3, 0.2)
  const boost = Math.min(vol * 3.5, 1.5)
  return Math.min(Math.max(base * (0.35 + boost), 0.2), 1.8)
}

const isAiSpeaking = computed(() => props.conversationState === 'ai_speaking')
const isThinking = computed(() => props.conversationState === 'thinking')

const micButtonLabel = computed(() => {
  if (isAiSpeaking.value) return 'Kai is speaking…'
  if (isThinking.value) return 'Thinking…'
  if (props.isMuted) return 'Microphone muted'
  if (props.micMode === 'push_to_talk') {
    return props.isTalking ? 'Listening to you…' : 'Hold Space or tap to talk'
  }
  return 'Listening…'
})
</script>

<template>
  <div class="w-full flex flex-col items-center justify-center select-none pt-2 pb-4">
    <!-- Voice-First Mode (Default) -->
    <div v-if="!isKeyboardMode" class="w-full max-w-[860px] mx-auto flex items-center justify-between px-6 sm:px-8">
      <!-- Left: Keyboard Button (Switch to text mode) - min 44x44px hit area with strong contrast & visible focus -->
      <button
        id="switchKeyboardBtn"
        type="button"
        class="w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
        aria-label="Switch to typing"
        title="Switch to typing"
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

      <!-- Center: Mic Button flanked by reactive waveform bars -->
      <div class="flex flex-col items-center justify-center">
        <div class="flex items-center space-x-3 sm:space-x-4">
          <!-- Left Waveform Bars: driven by real audio level without constant animation -->
          <div class="flex items-center space-x-1 sm:space-x-1.5 h-12" aria-hidden="true">
            <span
              v-for="(bar, i) in leftBars"
              :key="'l-' + i"
              class="w-1 sm:w-1.5 rounded-full transition-transform duration-100 ease-out"
              :class="isAiSpeaking ? 'bg-sky-500/80' : 'bg-coral/80'"
              :style="{
                height: `${28 * bar}px`,
                transform: `scaleY(${barScale(bar)})`,
              }"
            ></span>
          </div>

          <!-- Central 88px Coral Microphone Button with state awareness -->
          <div class="relative flex items-center justify-center">
            <!-- Concentric active ring: pulses when user is speaking or listening -->
            <div
              class="absolute -inset-2.5 sm:-inset-3 rounded-full border-2 pointer-events-none transition-all duration-300"
              :class="[
                isAiSpeaking ? 'opacity-0 scale-95' : '',
                props.isTalking ? 'opacity-100 scale-105 animate-pulse border-coral' : 'opacity-40 border-coral/30',
                isThinking ? 'opacity-70 animate-pulse border-amber-400' : ''
              ]"
            ></div>

            <button
              id="micBtn"
              type="button"
              class="w-20 h-20 sm:w-[88px] sm:h-[88px] rounded-full flex items-center justify-center transition-all transform cursor-pointer focus:outline-none focus:ring-4 select-none"
              :class="[
                isAiSpeaking
                  ? 'bg-surface-soft border-2 border-border text-ink-muted shadow-xs hover:bg-surface focus:ring-sky-200'
                  : isThinking
                  ? 'bg-amber-500 hover:bg-amber-600 text-white shadow-lg shadow-amber-500/20 focus:ring-amber-300'
                  : 'bg-coral hover:bg-[#ff5538] active:scale-95 text-white shadow-lg shadow-coral/30 focus:ring-coral/30',
                props.isTalking ? 'ring-4 ring-coral/40 scale-105' : ''
              ]"
              :disabled="props.disabled || isAiSpeaking"
              :aria-label="micButtonLabel"
              :title="micButtonLabel"
              @pointerdown="emit('press-talk')"
              @pointerup="emit('release-talk')"
              @pointerleave="emit('release-talk')"
              @keydown.space.prevent="emit('press-talk')"
              @keyup.space.prevent="emit('release-talk')"
              @keydown.enter.prevent="emit('press-talk')"
              @keyup.enter.prevent="emit('release-talk')"
            >
              <!-- Mic icon when user turn -->
              <svg
                v-if="!isAiSpeaking && !isThinking"
                class="w-9 h-9 sm:w-10 sm:h-10 text-white stroke-[2]"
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
                v-else-if="isAiSpeaking"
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

              <!-- Spinner icon when thinking -->
              <svg
                v-else
                class="w-8 h-8 text-white animate-spin"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
              >
                <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"></path>
              </svg>
            </button>
          </div>

          <!-- Right Waveform Bars: driven by real audio level -->
          <div class="flex items-center space-x-1 sm:space-x-1.5 h-12" aria-hidden="true">
            <span
              v-for="(bar, i) in rightBars"
              :key="'r-' + i"
              class="w-1 sm:w-1.5 rounded-full transition-transform duration-100 ease-out"
              :class="isAiSpeaking ? 'bg-sky-500/80' : 'bg-coral/80'"
              :style="{
                height: `${28 * bar}px`,
                transform: `scaleY(${barScale(bar)})`,
              }"
            ></span>
          </div>
        </div>

        <!-- Helper Text & Status label conveying state by text -->
        <div class="flex items-center gap-1.5 mt-3.5 tracking-normal">
          <span
            v-if="isThinking"
            class="flex items-center space-x-1 text-amber-600 font-semibold text-xs sm:text-sm"
          >
            <span class="w-1.5 h-1.5 rounded-full bg-amber-500 animate-bounce"></span>
            <span class="w-1.5 h-1.5 rounded-full bg-amber-500 animate-bounce [animation-delay:150ms]"></span>
            <span class="w-1.5 h-1.5 rounded-full bg-amber-500 animate-bounce [animation-delay:300ms]"></span>
            <span class="ml-1">Thinking…</span>
          </span>
          <p
            v-else
            class="text-xs sm:text-sm font-semibold transition-colors"
            :class="isAiSpeaking ? 'text-sky-700' : 'text-ink/80'"
          >
            {{ micButtonLabel }}
          </p>
        </div>
      </div>

      <!-- Right: Settings Gear Button - min 44x44px hit area with strong contrast & visible focus -->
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
    </div>

    <!-- Text Input Mode (When keyboard icon clicked) -->
    <div v-else class="w-full max-w-xl mx-auto flex items-center space-x-2.5 px-4">
      <button
        type="button"
        class="w-11 h-11 rounded-full border border-border bg-white text-coral hover:bg-slate-50 flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
        title="Switch back to voice"
        aria-label="Switch back to voice"
        @click="toggleKeyboardMode"
      >
        <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
          <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
          <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
          <line x1="12" x2="12" y1="19" y2="22"></line>
        </svg>
      </button>

      <input
        id="messageInput"
        v-model="draft"
        type="text"
        placeholder="Type your response here..."
        class="flex-1 bg-white border border-border rounded-full py-2.5 px-4 text-sm text-ink placeholder-ink-muted focus:outline-none focus:ring-2 focus:ring-coral/30 focus:border-coral transition shadow-2xs"
        @keydown.enter="send"
      />

      <button
        id="sendBtn"
        type="button"
        class="w-11 h-11 rounded-full bg-coral hover:bg-[#ff5538] text-white flex items-center justify-center transition shadow-xs cursor-pointer disabled:opacity-40 focus:outline-none focus:ring-2 focus:ring-coral/40"
        :disabled="!draft.trim() || props.disabled"
        aria-label="Send message"
        @click="send"
      >
        <svg class="w-4 h-4 ml-0.5 stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
          <path d="m22 2-7 20-4-9-9-4Z"></path>
          <path d="M22 2 11 13"></path>
        </svg>
      </button>

      <!-- Settings button in text mode -->
      <button
        id="textSettingsBtn"
        type="button"
        class="w-11 h-11 rounded-full border border-border bg-white text-ink hover:bg-slate-50 flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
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
    </div>
  </div>
</template>
