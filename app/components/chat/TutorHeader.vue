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

// Shared session: Hang Up ends media + socket but keeps history;
// Mute gates mic chunks (see useLiveSession mute-mid-turn guard).
const { isMuted, toggleMute, endCall } = useLiveSession()

const canHangUp = computed(
  () =>
    props.status === 'connecting' ||
    props.status === 'reconnecting' ||
    props.status === 'listening' ||
    props.status === 'speaking'
)

const statusText = computed(() => {
  if (props.status === 'idle') return 'Ready to talk'
  if (props.status === 'speaking') return `${props.persona || 'Kai'} Speaking…`
  if (props.status === 'listening') return 'Listening…'
  if (props.status === 'connecting') return props.statusMessage || 'Connecting…'
  if (props.status === 'reconnecting') return props.statusMessage || 'Reconnecting…'
  if (props.status === 'error') return props.statusMessage || 'Connection error'
  return props.statusMessage || 'Ready to talk'
})

const dotClass = computed(() => {
  if (props.status === 'speaking') return 'bg-sky-500 animate-pulse'
  if (props.status === 'listening') return 'bg-emerald-500 animate-pulse'
  if (props.status === 'connecting' || props.status === 'reconnecting') return 'bg-amber-500 animate-pulse'
  if (props.status === 'error') return 'bg-rose-500'
  return 'bg-emerald-500'
})

const textClass = computed(() => {
  if (props.status === 'speaking') return 'text-sky-600'
  if (props.status === 'connecting' || props.status === 'reconnecting') return 'text-amber-600'
  if (props.status === 'error') return 'text-rose-600'
  return 'text-emerald-600'
})

const avatarInitial = computed(() => (props.persona || 'Kai').charAt(0).toUpperCase())
const isKai = computed(() => (props.persona || 'Kai').toLowerCase() === 'kai')
</script>

<template>
  <div class="shrink-0 flex items-center space-x-4 pb-3 border-b border-slate-200/60">
    <div class="relative">
      <div
        class="w-12 h-12 sm:w-14 sm:h-14 rounded-full bg-teal-50 border-2 border-teal-200 flex items-center justify-center overflow-hidden"
      >
        <!-- Kai SVG Avatar -->
        <svg v-if="isKai" class="w-full h-full pt-1" viewBox="0 0 100 100" fill="none">
          <circle cx="50" cy="50" r="48" fill="#e6f4ea" />
          <path
            d="M50 22C38 22 32 30 32 40C32 46 36 50 36 56C36 60 40 64 50 64C60 64 64 60 64 56C64 50 68 46 68 40C68 30 62 22 50 22Z"
            fill="#2d3748"
          />
          <path
            d="M50 26C40 26 36 34 36 42C36 48 42 54 50 54C58 54 64 48 64 42C64 34 60 26 50 26Z"
            fill="#ffdfba"
          />
          <circle cx="44" cy="42" r="2.5" fill="#2d3748" />
          <circle cx="56" cy="42" r="2.5" fill="#2d3748" />
          <path
            d="M47 48C49 50 51 50 53 48"
            stroke="#d48a6e"
            stroke-width="2"
            stroke-linecap="round"
          />
          <path d="M24 96C24 76 34 68 50 68C66 68 76 76 76 96" fill="#0f766e" />
          <path d="M44 68L50 80L56 68" fill="white" />
        </svg>
        <span v-else class="text-2xl font-bold text-teal-800">{{ avatarInitial }}</span>
      </div>
      <span
        class="absolute bottom-0 right-0 w-3.5 h-3.5 border-2 border-[#f0f4f9] rounded-full"
        :class="dotClass"
      ></span>
    </div>
    <div>
      <div class="flex items-center space-x-2">
        <h2 class="text-lg sm:text-xl font-bold text-slate-800">
          {{ persona }}
        </h2>
        <!-- In-call controls: Mute + Hang Up (history-preserving, unlike Reset) -->
        <div v-if="canHangUp" class="flex items-center space-x-1.5 pl-1">
          <button
            id="muteBtn"
            type="button"
            class="p-1.5 rounded-lg text-xs font-semibold transition"
            :class="isMuted ? 'bg-rose-100 text-rose-700 hover:bg-rose-200' : 'bg-slate-100 text-slate-600 hover:bg-slate-200'"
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
            <svg v-else class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <line x1="2" x2="22" y1="2" y2="22"></line>
              <path d="M18.89 13.23A7.12 7.12 0 0 0 19 12v-2"></path>
              <path d="M5 5v11a7 7 0 0 0 12.68 4"></path>
              <path d="M9 5a3 3 0 0 1 6 0v7"></path>
              <line x1="12" x2="12" y1="19" y2="22"></line>
            </svg>
          </button>
          <button
            id="hangUpBtn"
            type="button"
            class="px-2.5 py-1.5 rounded-lg bg-rose-600 hover:bg-rose-700 text-white text-xs font-semibold transition shadow-sm"
            aria-label="End call (keep history)"
            title="End call (keep history)"
            @click="endCall"
          >
            End
          </button>
        </div>
      </div>
      <p class="text-xs text-slate-500 font-medium">AI Language Tutor</p>
      <div class="flex items-center space-x-1.5 mt-0.5">
        <span class="w-2 h-2 rounded-full" :class="dotClass"></span>
        <span class="text-xs font-semibold" :class="textClass">{{ statusText }}</span>
      </div>
    </div>
  </div>
</template>
