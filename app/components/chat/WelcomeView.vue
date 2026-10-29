<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    persona?: string
  }>(),
  {
    persona: 'Kai',
  }
)

const targetLanguage = defineModel<string>('targetLanguage', { default: 'English' })
const userLevel = defineModel<string>('userLevel', { default: 'Intermediate' })

const emit = defineEmits<{
  (e: 'start'): void
}>()

const avatarInitial = computed(() => (props.persona || 'Kai').charAt(0).toUpperCase())

const LANGUAGES = [
  'English',
  'Japanese',
  'Spanish',
  'French',
  'German',
  'Mandarin Chinese',
] as const

const LEVELS = [
  { value: 'Beginner', label: 'Beginner (A1 - A2)' },
  { value: 'Intermediate', label: 'Intermediate (B1 - B2)' },
  { value: 'Advanced', label: 'Advanced (C1 - C2)' },
] as const
</script>

<template>
  <div class="flex-1 flex flex-col items-center justify-center text-center px-4 py-12 max-w-lg mx-auto">
    <!-- Monogram Avatar Tile -->
    <div class="mb-6 relative">
      <div
        class="w-20 h-20 sm:w-24 sm:h-24 rounded-3xl bg-gradient-to-br from-slate-900 to-slate-800 text-white font-bold text-3xl sm:text-4xl flex items-center justify-center shadow-md border border-slate-700/40 select-none tracking-tight"
      >
        {{ avatarInitial }}
      </div>
      <span
        class="absolute -bottom-1 -right-1 w-4 h-4 bg-emerald-500 border-2 border-white rounded-full shadow-xs"
        title="Ready to connect"
      ></span>
    </div>

    <!-- Title & Context -->
    <h1 class="text-2xl sm:text-3xl font-bold text-slate-900 tracking-tight mb-2">
      Practice with {{ persona }}
    </h1>
    <p class="text-sm sm:text-base text-slate-500 font-normal max-w-sm mb-6">
      Real-time AI voice partner for conversational fluency
    </p>

    <!-- Interactive Selectors for Target Language & Level -->
    <div class="flex flex-wrap items-center justify-center gap-2 sm:gap-3 mb-8">
      <!-- Language Selector Capsule -->
      <div class="relative inline-flex items-center">
        <select
          id="welcomeLanguageSelect"
          v-model="targetLanguage"
          class="appearance-none bg-white hover:bg-slate-50 border border-slate-200/90 hover:border-slate-300 text-slate-800 text-xs sm:text-sm font-medium py-2 pl-3.5 pr-8 rounded-full shadow-xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-emerald-500/20 focus:border-emerald-500 transition-all"
          title="Select Target Language"
        >
          <option v-for="lang in LANGUAGES" :key="lang" :value="lang">
            {{ lang }}
          </option>
        </select>
        <svg
          class="w-3.5 h-3.5 text-slate-400 absolute right-3 pointer-events-none"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2.5"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="m6 9 6 6 6-6" />
        </svg>
      </div>

      <!-- Level Selector Capsule -->
      <div class="relative inline-flex items-center">
        <select
          id="welcomeLevelSelect"
          v-model="userLevel"
          class="appearance-none bg-white hover:bg-slate-50 border border-slate-200/90 hover:border-slate-300 text-slate-800 text-xs sm:text-sm font-medium py-2 pl-3.5 pr-8 rounded-full shadow-xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-emerald-500/20 focus:border-emerald-500 transition-all"
          title="Select Proficiency Level"
        >
          <option v-for="lvl in LEVELS" :key="lvl.value" :value="lvl.value">
            {{ lvl.label }}
          </option>
        </select>
        <svg
          class="w-3.5 h-3.5 text-slate-400 absolute right-3 pointer-events-none"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2.5"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="m6 9 6 6 6-6" />
        </svg>
      </div>
    </div>

    <!-- Start Call Button -->
    <button
      id="startSessionBtn"
      type="button"
      class="px-8 py-3.5 rounded-2xl bg-emerald-600 hover:bg-emerald-500 active:scale-95 text-white font-semibold text-sm sm:text-base flex items-center space-x-2.5 shadow-lg shadow-emerald-900/20 transition-all cursor-pointer"
      @click="emit('start')"
    >
      <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
        <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
        <line x1="12" x2="12" y1="19" y2="22"></line>
      </svg>
      <span>Start Conversation</span>
    </button>
  </div>
</template>
