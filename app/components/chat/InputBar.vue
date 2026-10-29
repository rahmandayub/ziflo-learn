<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useLiveSession, type MicMode } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{
    micMode: MicMode
    isTalking: boolean
    isMuted?: boolean
    displayedVolume: number
    disabled?: boolean
  }>(),
  {
    disabled: false,
    isMuted: false,
  }
)

const emit = defineEmits<{
  (e: 'send-text', text: string): void
  (e: 'toggle-mute'): void
  (e: 'press-talk'): void
  (e: 'release-talk'): void
  (e: 'update:micMode', mode: MicMode): void
}>()

// Settings entry points call the shared store DIRECTLY via native listeners
// (bound below). This guarantees the tap always reaches the single
// showSettings ref — independent of template event wiring, which can go stale
// across hot updates while the button element itself stays hittable.
const { toggleSettings } = useLiveSession()
const voiceSettingsBtn = ref<HTMLButtonElement | null>(null)
const textSettingsBtn = ref<HTMLButtonElement | null>(null)

const onSettingsTap = () => {
  toggleSettings()
}

onMounted(() => {
  voiceSettingsBtn.value?.addEventListener('click', onSettingsTap)
  textSettingsBtn.value?.addEventListener('click', onSettingsTap)
})

onUnmounted(() => {
  voiceSettingsBtn.value?.removeEventListener('click', onSettingsTap)
  textSettingsBtn.value?.removeEventListener('click', onSettingsTap)
})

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

// Waveform bar heights computed based on volume
const leftBars = [0.35, 0.65, 0.45, 0.9, 0.55]
const rightBars = [0.55, 0.9, 0.45, 0.65, 0.35]

const barScale = (base: number) => {
  if (!props.isTalking && props.displayedVolume < 0.02) return base
  const boost = Math.min(props.displayedVolume * 3, 1.2)
  return Math.min(Math.max(base * (1 + boost), 0.25), 1.5)
}
</script>

<template>
  <div class="w-full flex flex-col items-center justify-center select-none pt-2 pb-5">
    <!-- Voice-First Mode (Default) -->
    <div v-if="!isKeyboardMode" class="w-full max-w-[860px] mx-auto flex items-center justify-between px-6 sm:px-8">
      <!-- Left: Keyboard Button (Switch to text mode) -->
      <button
        id="switchKeyboardBtn"
        type="button"
        class="w-10 h-10 rounded-full border border-border/80 bg-white/70 hover:bg-white text-ink/70 hover:text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
        aria-label="Switch to typing"
        title="Switch to typing"
        @click="toggleKeyboardMode"
      >
        <svg
          class="w-5 h-5 stroke-[1.75]"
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

      <!-- Center: Mic Button flanked by coral waveform bars -->
      <div class="flex flex-col items-center justify-center">
        <div class="flex items-center space-x-3 sm:space-x-4">
          <!-- Left Waveform Bars -->
          <div class="flex items-center space-x-1 sm:space-x-1.5 h-12">
            <span
              v-for="(bar, i) in leftBars"
              :key="'l-' + i"
              class="w-1 sm:w-1.5 rounded-full bg-coral/60 transition-transform duration-150"
              :style="{
                height: `${28 * bar}px`,
                transform: `scaleY(${barScale(bar)})`,
              }"
            ></span>
          </div>

          <!-- Central 88px Coral Microphone Button -->
          <div class="relative flex items-center justify-center">
            <!-- Concentric active ring -->
            <div
              class="absolute -inset-2.5 sm:-inset-3 rounded-full border border-coral/30 pointer-events-none transition-opacity"
              :class="props.isTalking ? 'opacity-100 scale-105 animate-pulse' : 'opacity-40'"
            ></div>

            <button
              id="micBtn"
              type="button"
              class="w-20 h-20 sm:w-[88px] sm:h-[88px] rounded-full bg-coral hover:bg-[#ff5538] active:scale-95 text-white flex items-center justify-center shadow-lg shadow-coral/30 transition transform cursor-pointer focus:outline-none focus:ring-4 focus:ring-coral/25 select-none"
              :class="{ 'ring-4 ring-coral/40': props.isTalking }"
              :disabled="props.disabled"
              aria-label="Hold Space or tap to talk"
              @pointerdown="emit('press-talk')"
              @pointerup="emit('release-talk')"
              @pointerleave="emit('release-talk')"
              @keydown.space.prevent="emit('press-talk')"
              @keyup.space.prevent="emit('release-talk')"
              @keydown.enter.prevent="emit('press-talk')"
              @keyup.enter.prevent="emit('release-talk')"
            >
              <svg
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
            </button>
          </div>

          <!-- Right Waveform Bars -->
          <div class="flex items-center space-x-1 sm:space-x-1.5 h-12">
            <span
              v-for="(bar, i) in rightBars"
              :key="'r-' + i"
              class="w-1 sm:w-1.5 rounded-full bg-coral/60 transition-transform duration-150"
              :style="{
                height: `${28 * bar}px`,
                transform: `scaleY(${barScale(bar)})`,
              }"
            ></span>
          </div>
        </div>

        <!-- Helper Text -->
        <p class="text-xs sm:text-sm text-ink-muted font-medium mt-3.5 tracking-normal">
          Hold Space or tap to talk
        </p>
      </div>

      <!-- Right: Settings Gear Button (native-bound, see script) -->
      <button
        id="bottomSettingsBtn"
        ref="voiceSettingsBtn"
        type="button"
        class="w-10 h-10 rounded-full border border-border/80 bg-white/70 hover:bg-white text-ink/70 hover:text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
        aria-label="Conversation settings"
        title="Conversation settings"
      >
        <svg
          class="w-5 h-5 stroke-[1.75]"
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
    <div v-else class="w-full max-w-xl mx-auto flex items-center space-x-2 px-4">
      <button
        type="button"
        class="p-2.5 rounded-full border border-border bg-white text-coral hover:bg-slate-50 transition cursor-pointer"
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
        class="flex-1 bg-white border border-border rounded-full py-2.5 px-4 text-sm text-ink placeholder-ink-muted focus:outline-none focus:ring-2 focus:ring-coral/20 focus:border-coral"
        @keydown.enter="send"
      />

      <button
        id="sendBtn"
        type="button"
        class="w-10 h-10 rounded-full bg-coral hover:bg-[#ff5538] text-white flex items-center justify-center transition shadow-xs cursor-pointer disabled:opacity-40"
        :disabled="!draft.trim() || props.disabled"
        aria-label="Send message"
        @click="send"
      >
        <svg class="w-4 h-4 ml-0.5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
          <path d="m22 2-7 20-4-9-9-4Z"></path>
          <path d="M22 2 11 13"></path>
        </svg>
      </button>

      <!-- Settings: same single entry point as the voice-mode gear (native-bound) -->
      <button
        id="textSettingsBtn"
        ref="textSettingsBtn"
        type="button"
        class="w-10 h-10 rounded-full border border-border bg-white text-ink/70 hover:text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
        aria-label="Conversation settings"
        title="Conversation settings"
      >
        <svg
          class="w-5 h-5 stroke-[1.75]"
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
