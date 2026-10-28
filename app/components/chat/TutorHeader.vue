<script setup lang="ts">
import { computed } from 'vue'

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

const statusText = computed(() => {
  if (props.status === 'idle') return 'Ready to talk'
  if (props.status === 'speaking') return `${props.persona || 'Kai'} Speaking…`
  if (props.status === 'listening') return 'Listening…'
  if (props.status === 'connecting') return props.statusMessage || 'Connecting…'
  if (props.status === 'error') return props.statusMessage || 'Connection error'
  return props.statusMessage || 'Ready to talk'
})

const dotClass = computed(() => {
  if (props.status === 'speaking') return 'bg-sky-500 animate-pulse'
  if (props.status === 'listening') return 'bg-emerald-500 animate-pulse'
  if (props.status === 'connecting') return 'bg-amber-500 animate-pulse'
  if (props.status === 'error') return 'bg-rose-500'
  return 'bg-emerald-500'
})

const textClass = computed(() => {
  if (props.status === 'speaking') return 'text-sky-600'
  if (props.status === 'connecting') return 'text-amber-600'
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
      </div>
      <p class="text-xs text-slate-500 font-medium">AI Language Tutor</p>
      <div class="flex items-center space-x-1.5 mt-0.5">
        <span class="w-2 h-2 rounded-full" :class="dotClass"></span>
        <span class="text-xs font-semibold" :class="textClass">{{ statusText }}</span>
      </div>
    </div>
  </div>
</template>
