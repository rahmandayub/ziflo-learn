<script setup lang="ts">
import { computed, ref } from 'vue'
import type { MicMode } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{
    micMode: MicMode
    isTalking: boolean
    displayedVolume: number
    disabled?: boolean
  }>(),
  { disabled: false }
)

const emit = defineEmits<{
  (e: 'send-text', text: string): void
  (e: 'press-talk'): void
  (e: 'release-talk'): void
}>()

const draft = ref('')

// Per-mode input placeholder (ChatPage owns the mode; bar renders it).
const placeholder = computed(() => {
  if (props.micMode === 'text') return 'Type your response here...'
  if (props.micMode === 'open_mic') return 'Listening continuously... Say something!'
  return 'Type a message or press Spacebar to speak...'
})

const micDisabled = computed(() => props.micMode === 'text' || props.disabled)

// Empty tap sends nothing: trim + drop empties before emitting.
const send = () => {
  if (props.disabled) return
  const text = draft.value.trim()
  if (!text) return
  emit('send-text', text)
  draft.value = ''
}

const onMicPointerDown = (e: PointerEvent) => {
  if (micDisabled.value) return
  // Keep the whole press/release gesture on the button even if the
  // pointer slides off; ChatPage's global pointerup is the backstop.
  try {
    ;(e.currentTarget as HTMLElement)?.setPointerCapture?.(e.pointerId)
  } catch {}
  emit('press-talk')
}

const onMicPointerEnd = () => {
  if (micDisabled.value) return
  emit('release-talk')
}

// 5 preview bars; idle floor so the control never fully collapses.
// Bars are frozen (no bounce) when volume is silent — see barPaused.
const BAR_BASE = [35, 85, 50, 100, 60]
const barHeight = (base: number) => {
  const v = Math.min(1, Math.max(0, props.displayedVolume))
  return Math.max(12, Math.round(base * (0.3 + v * 1.2)))
}
const barPaused = computed(() => props.displayedVolume < 0.02)
</script>

<template>
  <div class="bg-white rounded-2xl p-2 sm:p-2.5 border border-slate-200/90 shadow-sm flex items-center space-x-2">
    <!-- Mic Trigger Button (PTT hold; disabled in text mode) -->
    <button
      id="micBtn"
      type="button"
      class="p-3 text-slate-600 hover:text-blue-600 hover:bg-blue-50 rounded-xl transition duration-150 relative select-none disabled:opacity-40 disabled:pointer-events-none focus-visible:ring-2 focus-visible:ring-blue-500"
      :class="props.isTalking ? 'text-rose-600 bg-rose-50' : ''"
      :disabled="micDisabled"
      :aria-pressed="props.isTalking"
      aria-label="Microphone (hold to talk)"
      @pointerdown="onMicPointerDown"
      @pointerup="onMicPointerEnd"
      @pointercancel="onMicPointerEnd"
    >
      <svg
        class="w-5 h-5"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
        <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
        <line x1="12" x2="12" y1="19" y2="22"></line>
      </svg>
    </button>

    <!-- Text Input Field -->
    <input
      id="messageInput"
      v-model="draft"
      type="text"
      :placeholder="placeholder"
      :disabled="props.disabled"
      class="flex-1 bg-transparent border-0 py-2 text-sm text-slate-800 placeholder-slate-500 focus:outline-none disabled:opacity-50"
      @keydown.enter="send"
    />

    <!-- Dynamic Waveform Preview (5 bars scaled by displayedVolume).
         Always in DOM (incl. mobile, compact) so level feedback is not desktop-only.
         Frozen when silent to avoid fake activity. -->
    <div id="soundWavePreview" class="flex items-center space-x-1 h-6 px-2" aria-hidden="true">
      <div
        v-for="(base, i) in BAR_BASE"
        :key="i"
        class="audio-bar w-1 bg-blue-500 rounded-full"
        :class="{ 'audio-bar-paused': barPaused }"
        :style="{ height: barHeight(base) + '%' }"
      ></div>
    </div>

    <!-- Send Button (visible only in text mode) -->
    <button
      v-if="props.micMode === 'text'"
      id="sendBtn"
      type="button"
      class="w-10 h-10 bg-blue-600 hover:bg-blue-700 active:scale-95 text-white rounded-full flex items-center justify-center transition shadow-md shadow-blue-500/20 disabled:opacity-40 disabled:pointer-events-none"
      aria-label="Send Message"
      :disabled="props.disabled"
      @click="send"
    >
      <svg
        class="w-5 h-5 ml-0.5"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="m22 2-7 20-4-9-9-4Z"></path>
        <path d="M22 2 11 13"></path>
      </svg>
    </button>
  </div>
</template>
