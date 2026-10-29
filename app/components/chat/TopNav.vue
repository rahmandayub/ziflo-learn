<script setup lang="ts">
import { computed } from 'vue'

type NavStatus = 'idle' | 'connecting' | 'reconnecting' | 'listening' | 'speaking' | 'error'

const props = withDefaults(
  defineProps<{
    status: NavStatus | string
    persona?: string
    targetLanguage?: string
    userLevel?: string
  }>(),
  {
    persona: 'Kai',
    targetLanguage: 'English',
    userLevel: 'Intermediate',
  }
)

const emit = defineEmits<{
  (e: 'open-focus'): void
  (e: 'toggle-settings'): void
  (e: 'request-reset'): void
  (e: 'end-call'): void
}>()

const isFocusDisabled = computed(
  () => props.status === 'idle' || props.status === 'connecting' || props.status === 'error'
)
const showReset = computed(() => props.status !== 'idle')

const canHangUp = computed(
  () =>
    props.status === 'connecting' ||
    props.status === 'reconnecting' ||
    props.status === 'listening' ||
    props.status === 'speaking'
)

const avatarInitial = computed(() => (props.persona || 'Kai').charAt(0).toUpperCase())

const statusLabel = computed(() => {
  if (props.status === 'idle') return 'Ready'
  if (props.status === 'speaking') return 'Speaking'
  if (props.status === 'listening') return 'Listening'
  if (props.status === 'connecting') return 'Connecting'
  if (props.status === 'reconnecting') return 'Reconnecting'
  if (props.status === 'error') return 'Error'
  return 'Ready'
})

const dotClass = computed(() => {
  if (props.status === 'speaking') return 'bg-sky-500 animate-pulse'
  if (props.status === 'listening') return 'bg-emerald-500 animate-pulse'
  if (props.status === 'connecting' || props.status === 'reconnecting') return 'bg-amber-500 animate-pulse'
  if (props.status === 'error') return 'bg-rose-500'
  return 'bg-emerald-500'
})

const statusBadgeClass = computed(() => {
  if (props.status === 'speaking') return 'bg-sky-50 text-sky-700 border-sky-200'
  if (props.status === 'listening') return 'bg-emerald-50 text-emerald-700 border-emerald-200'
  if (props.status === 'connecting' || props.status === 'reconnecting') return 'bg-amber-50 text-amber-700 border-amber-200'
  if (props.status === 'error') return 'bg-rose-50 text-rose-700 border-rose-200'
  return 'bg-slate-50 text-slate-700 border-slate-200'
})
</script>

<template>
  <header
    class="w-full shrink-0 bg-white/95 backdrop-blur border-b border-slate-100 z-40 px-3 sm:px-6 py-2.5 flex items-center justify-between shadow-xs transition-all"
  >
    <!-- Left: Brand + Active Session Meta -->
    <div class="flex items-center space-x-3 sm:space-x-3.5 min-w-0">
      <!-- Brand / Logo -->
      <div class="flex items-center space-x-2 shrink-0">
        <svg class="w-7 h-7 sm:w-8 sm:h-8 rounded-lg shadow-xs shrink-0" viewBox="0 0 36 36" fill="none">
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
        <span class="text-xl sm:text-2xl font-bold tracking-tight text-slate-900">Ziflo</span>
      </div>

      <!-- Idle Tagline -->
      <template v-if="status === 'idle'">
        <div class="h-4 w-px bg-slate-300 hidden sm:block"></div>
        <span class="text-xs sm:text-sm text-slate-500 font-medium hidden sm:inline truncate">
          Practice Languages. Real Conversations.
        </span>
      </template>

      <!-- Active Session Tutor Pill (When In-Call / status !== 'idle') -->
      <template v-else>
        <div class="h-4 w-px bg-slate-200"></div>
        <div class="flex items-center space-x-2 sm:space-x-2.5 min-w-0">
          <div class="relative shrink-0">
            <div
              class="w-7 h-7 sm:w-8 sm:h-8 rounded-xl bg-gradient-to-br from-slate-900 to-slate-800 text-white font-bold text-xs flex items-center justify-center border border-slate-700/40 select-none shadow-xs"
            >
              {{ avatarInitial }}
            </div>
            <span
              class="absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 border-2 border-white rounded-full shadow-xs"
              :class="dotClass"
            ></span>
          </div>
          <div class="flex items-center space-x-1.5 sm:space-x-2 min-w-0">
            <span class="text-xs sm:text-sm font-bold text-slate-900 truncate">{{ persona }}</span>
            <span
              class="inline-flex items-center space-x-1 px-1.5 sm:px-2 py-0.5 rounded-full text-[10px] sm:text-[11px] font-semibold border transition-all shrink-0"
              :class="statusBadgeClass"
            >
              <span class="w-1.5 h-1.5 rounded-full" :class="dotClass"></span>
              <span>{{ statusLabel }}</span>
            </span>
            <span class="text-[11px] text-slate-400 font-medium hidden md:inline truncate">
              · {{ targetLanguage }} ({{ userLevel }})
            </span>
          </div>
        </div>
      </template>
    </div>

    <!-- Right Actions -->
    <div class="flex items-center space-x-1.5 sm:space-x-2 relative shrink-0">
      <!-- Hang Up / End Call Button (Shown when canHangUp) -->
      <button
        v-if="canHangUp"
        id="hangUpBtn"
        type="button"
        class="flex items-center space-x-1 px-2.5 sm:px-3 py-1.5 rounded-xl bg-rose-50 hover:bg-rose-100 text-rose-700 border border-rose-200 text-xs font-semibold transition shadow-xs cursor-pointer"
        aria-label="End session"
        title="End session"
        @click="emit('end-call')"
      >
        <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round">
          <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
          <line x1="22" x2="2" y1="2" y2="22"></line>
        </svg>
        <span class="hidden sm:inline">End</span>
      </button>

      <!-- Focus Mode Trigger -->
      <button
        id="openFocusModeBtn"
        class="flex items-center space-x-1.5 px-2.5 sm:px-3 py-1.5 sm:py-2 bg-slate-100 hover:bg-slate-200 text-slate-700 text-xs sm:text-sm font-semibold rounded-xl transition shadow-xs"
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
        class="p-2 sm:p-2.5 rounded-xl bg-slate-100 hover:bg-slate-200 text-slate-700 transition relative shadow-xs"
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
        class="flex items-center space-x-1.5 px-2.5 sm:px-3 py-1.5 sm:py-2 bg-red-50 hover:bg-red-100 text-red-600 rounded-xl transition text-xs sm:text-sm font-semibold shadow-xs"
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
