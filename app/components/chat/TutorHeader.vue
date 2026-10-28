<script setup lang="ts">
import { computed } from 'vue'
import { useLiveSession } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{
    status?: string
    statusMessage?: string
    persona?: string
  }>(),
  {
    status: 'idle',
    statusMessage: '',
    persona: 'Kai',
  }
)

const { isMuted, toggleMute, endCall, targetLanguage, userLevel } = useLiveSession()

const canHangUp = computed(
  () =>
    props.status === 'connecting' ||
    props.status === 'reconnecting' ||
    props.status === 'listening' ||
    props.status === 'speaking'
)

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

const avatarInitial = computed(() => (props.persona || 'Kai').charAt(0).toUpperCase())
</script>

<template>
  <div class="shrink-0 flex items-center justify-between pb-3.5 pt-1 border-b border-slate-200/70">
    <!-- Left: Avatar + Title & Meta -->
    <div class="flex items-center space-x-3.5">
      <!-- Monogram Initial Avatar -->
      <div class="relative shrink-0">
        <div
          class="w-11 h-11 sm:w-12 sm:h-12 rounded-2xl bg-gradient-to-br from-slate-900 to-slate-800 text-white font-bold text-lg sm:text-xl flex items-center justify-center shadow-xs border border-slate-700/40 select-none tracking-tight"
        >
          {{ avatarInitial }}
        </div>
        <span
          class="absolute -bottom-0.5 -right-0.5 w-3 h-3 border-2 border-white rounded-full shadow-xs"
          :class="dotClass"
        ></span>
      </div>

      <!-- Info Stack -->
      <div class="flex flex-col">
        <div class="flex items-center space-x-2">
          <h2 class="text-base sm:text-lg font-bold text-slate-900 leading-tight">
            {{ persona }}
          </h2>
          <!-- Status Pill -->
          <span
            class="inline-flex items-center space-x-1 px-2 py-0.5 rounded-full text-[11px] font-semibold border transition-all"
            :class="statusBadgeClass"
          >
            <span class="w-1.5 h-1.5 rounded-full" :class="dotClass"></span>
            <span>{{ statusLabel }}</span>
          </span>
        </div>
        <p class="text-xs text-slate-500 font-medium flex items-center space-x-1.5 mt-0.5">
          <span>AI Language Tutor</span>
          <span class="text-slate-300">·</span>
          <span class="text-slate-600 font-semibold">{{ targetLanguage }} ({{ userLevel }})</span>
        </p>
      </div>
    </div>

    <!-- Right: In-Call Action Bar -->
    <div v-if="canHangUp" class="flex items-center space-x-2">
      <!-- Mute Button -->
      <button
        id="muteBtn"
        type="button"
        class="p-2 rounded-xl text-xs font-semibold transition border shadow-xs"
        :class="isMuted ? 'bg-rose-50 text-rose-700 border-rose-200 hover:bg-rose-100' : 'bg-white text-slate-700 border-slate-200 hover:bg-slate-50'"
        :aria-pressed="isMuted"
        :aria-label="isMuted ? 'Unmute microphone' : 'Mute microphone'"
        :title="isMuted ? 'Unmute' : 'Mute'"
        @click="toggleMute"
      >
        <svg v-if="!isMuted" class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
          <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
          <line x1="12" x2="12" y1="19" y2="22"></line>
        </svg>
        <svg v-else class="w-4 h-4 text-rose-600" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <line x1="2" x2="22" y1="2" y2="22"></line>
          <path d="M18.89 13.23A7.12 7.12 0 0 0 19 12v-2"></path>
          <path d="M5 5v11a7 7 0 0 0 12.68 4"></path>
          <path d="M9 5a3 3 0 0 1 6 0v7"></path>
          <line x1="12" x2="12" y1="19" y2="22"></line>
        </svg>
      </button>

      <!-- End Call Button -->
      <button
        id="hangUpBtn"
        type="button"
        class="px-3.5 py-2 rounded-xl bg-rose-50 hover:bg-rose-100 text-rose-700 border border-rose-200 text-xs font-semibold transition shadow-xs flex items-center space-x-1.5"
        aria-label="End call (keep history)"
        title="End call (keep history)"
        @click="endCall"
      >
        <svg class="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round">
          <path d="M10.68 13.31a16 16 0 0 0 3.41 2.6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7 2 2 0 0 1 1.72 2v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.42 19.42 0 0 1-6-6 19.8 19.8 0 0 1-3.11-8.69A2 2 0 0 1 4.1 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91"></path>
          <line x1="22" x2="2" y1="2" y2="22"></line>
        </svg>
        <span>End</span>
      </button>
    </div>
  </div>
</template>
