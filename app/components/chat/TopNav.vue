<script setup lang="ts">
import { computed } from 'vue'

type NavStatus = 'idle' | 'connecting' | 'reconnecting' | 'listening' | 'speaking' | 'error'

const props = defineProps<{
  status: NavStatus | string
}>()

const emit = defineEmits<{
  (e: 'open-focus'): void
  (e: 'toggle-settings'): void
  (e: 'request-reset'): void
}>()

const isFocusDisabled = computed(
  () => props.status === 'idle' || props.status === 'connecting' || props.status === 'error'
)
const showReset = computed(() => props.status !== 'idle')
</script>

<template>
  <header
    class="w-full shrink-0 bg-white/95 backdrop-blur border-b border-slate-100 z-40 px-4 sm:px-8 py-3 flex items-center justify-between shadow-sm"
  >
    <!-- Brand / Logo -->
    <div class="flex items-center space-x-3.5">
      <div class="flex items-center space-x-2">
        <svg class="w-8 h-8 rounded-lg shadow-sm" viewBox="0 0 36 36" fill="none">
          <rect width="36" height="36" rx="8" fill="#0284c7" />
          <path
            d="M10 12L26 12L12 24L26 24"
            stroke="white"
            stroke-width="3.5"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
          <circle cx="24" cy="18" r="3" fill="#38bdf8" />
        </svg>
        <span class="text-2xl font-bold tracking-tight text-slate-900">Ziflo</span>
      </div>
      <div class="h-4 w-px bg-slate-300 hidden sm:block"></div>
      <span class="text-xs sm:text-sm text-slate-500 font-medium hidden sm:inline"
        >Practice Languages. Real Conversations.</span
      >
    </div>

    <!-- Right Actions -->
    <div class="flex items-center space-x-2 relative">
      <!-- Focus Mode Trigger -->
      <button
        id="openFocusModeBtn"
        class="flex items-center space-x-1.5 px-3 py-2 bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs sm:text-sm font-semibold rounded-xl transition shadow-sm"
        :class="{ 'opacity-50 pointer-events-none': isFocusDisabled }"
        :disabled="isFocusDisabled"
        title="Enter Focus Mode (Distraction-free live transcription)"
        aria-label="Enter Focus Mode"
        @click="emit('open-focus')"
      >
        <svg
          class="w-4 h-4 text-sky-600"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"></path>
          <path d="M19 3v4"></path>
          <path d="M21 5h-4"></path>
        </svg>
        <span class="hidden md:inline">Focus Mode</span>
      </button>

      <!-- Settings Button -->
      <button
        id="settingsBtn"
        class="p-2.5 rounded-xl bg-slate-100 hover:bg-slate-200 text-slate-700 transition relative shadow-sm"
        aria-label="Session Settings"
        @click="emit('toggle-settings')"
      >
        <svg
          class="w-4 h-4"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path
            d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"
          ></path>
          <circle cx="12" cy="12" r="3"></circle>
        </svg>
      </button>

      <!-- Reset Conversation Button (hidden in idle) -->
      <button
        v-if="showReset"
        id="topResetBtn"
        class="flex items-center space-x-1.5 px-3 py-2 bg-red-50 hover:bg-red-100 text-red-600 rounded-xl transition text-xs sm:text-sm font-semibold shadow-sm"
        title="Reset Session"
        aria-label="Reset Session"
        @click="emit('request-reset')"
      >
        <svg
          class="w-4 h-4"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"></path>
          <path d="M3 3v5h5"></path>
        </svg>
        <span class="hidden sm:inline">Reset</span>
      </button>

      <!-- Settings popover slot (shell owns visibility) -->
      <slot name="popover" />
    </div>
  </header>
</template>
