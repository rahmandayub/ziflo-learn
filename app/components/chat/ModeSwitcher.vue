<script setup lang="ts">
import type { MicMode } from '~/composables/useLiveSession'

// v-model:micMode — switching modes mid-call ends any stale open-mic turn
// via the store's watch(micMode); ChatPage also forces talk off.
const micMode = defineModel<MicMode>('micMode', { required: true })

const SEG_BASE =
  'flex-1 sm:flex-none flex items-center justify-center space-x-1.5 px-3.5 py-1.5 rounded-xl transition'
const ACTIVE = 'bg-white text-blue-600 shadow-sm'
const IDLE = 'text-slate-600 hover:text-slate-900'
</script>

<template>
  <div class="w-full sm:w-auto bg-slate-200/80 p-1 rounded-2xl flex items-center space-x-1 text-xs font-semibold" role="radiogroup" aria-label="Microphone mode">
    <!-- Push-to-talk (default) -->
    <button
      id="modePtt"
      type="button"
      role="radio"
      :aria-checked="micMode === 'push_to_talk'"
      :class="[SEG_BASE, micMode === 'push_to_talk' ? ACTIVE : IDLE]"
      @click="micMode = 'push_to_talk'"
    >
      <svg
        class="w-3.5 h-3.5"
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
      <span>Push-to-talk</span>
    </button>

    <!-- Open mic -->
    <button
      id="modeOpenMic"
      type="button"
      role="radio"
      :aria-checked="micMode === 'open_mic'"
      :class="[SEG_BASE, micMode === 'open_mic' ? ACTIVE : IDLE]"
      @click="micMode = 'open_mic'"
    >
      <svg
        class="w-3.5 h-3.5"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M18 20V10"></path>
        <path d="M12 20V4"></path>
        <path d="M6 20v-6"></path>
      </svg>
      <span>Open mic</span>
    </button>

    <!-- Text only -->
    <button
      id="modeText"
      type="button"
      role="radio"
      :aria-checked="micMode === 'text'"
      :class="[SEG_BASE, micMode === 'text' ? ACTIVE : IDLE]"
      @click="micMode = 'text'"
    >
      <svg
        class="w-3.5 h-3.5"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <rect width="20" height="16" x="2" y="4" rx="2"></rect>
        <path d="M6 8h.01"></path>
        <path d="M10 8h.01"></path>
        <path d="M14 8h.01"></path>
        <path d="M18 8h.01"></path>
        <path d="M8 12h.01"></path>
        <path d="M12 12h.01"></path>
        <path d="M16 12h.01"></path>
        <path d="M7 16h10"></path>
      </svg>
      <span>Text</span>
    </button>
  </div>
</template>
