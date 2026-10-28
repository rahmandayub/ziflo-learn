<script setup lang="ts">
import { computed, ref } from 'vue'
import type { MicMode } from '~/composables/useLiveSession'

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
</script>

<template>
  <div class="bg-white rounded-2xl p-2 sm:p-2.5 border border-slate-200/90 shadow-sm flex items-center space-x-2">
    <!-- Mic Trigger Button: usable for mute / unmute toggle -->
    <button
      id="micBtn"
      type="button"
      class="p-2.5 rounded-xl transition duration-150 relative select-none disabled:opacity-40 disabled:pointer-events-none focus-visible:ring-2 focus-visible:ring-blue-500 cursor-pointer"
      :class="props.isMuted
        ? 'bg-rose-50 text-rose-600 border border-rose-200 hover:bg-rose-100'
        : props.isTalking
        ? 'text-emerald-600 bg-emerald-50'
        : 'text-slate-600 hover:text-slate-900 hover:bg-slate-100'"
      :disabled="micDisabled"
      :aria-pressed="props.isMuted"
      :aria-label="props.isMuted ? 'Unmute microphone' : 'Mute microphone'"
      :title="props.isMuted ? 'Unmute microphone' : 'Mute microphone'"
      @click="emit('toggle-mute')"
    >
      <svg
        v-if="!props.isMuted"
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
      <svg
        v-else
        class="w-5 h-5 text-rose-600"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <line x1="2" x2="22" y1="2" y2="22"></line>
        <path d="M18.89 13.23A7.12 7.12 0 0 0 19 12v-2"></path>
        <path d="M5 5v11a7 7 0 0 0 12.68 4"></path>
        <path d="M9 5a3 3 0 0 1 6 0v7"></path>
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
