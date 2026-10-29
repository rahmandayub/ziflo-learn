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
  (e: 'toggle-settings'): void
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
  <div class="flex-1 flex flex-col items-center justify-center text-center px-4 py-8 max-w-lg mx-auto select-none">
    <!-- Centered Brand Identity -->
    <div class="flex items-center space-x-2.5 mb-5">
      <svg class="w-8 h-8 rounded-xl shadow-xs shrink-0" viewBox="0 0 36 36" fill="none">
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
      <span class="text-2xl font-extrabold tracking-tight text-slate-900">Ziflo</span>
    </div>

    <!-- Ambient Persona Pill -->
    <div class="inline-flex items-center space-x-2 px-3 py-1.5 rounded-full bg-white/80 border border-slate-200/90 shadow-xs text-xs font-semibold text-slate-700 mb-5">
      <span class="w-5 h-5 rounded-lg bg-slate-900 text-white font-bold text-[10px] flex items-center justify-center shadow-xs">
        {{ avatarInitial }}
      </span>
      <span class="w-1.5 h-1.5 rounded-full bg-emerald-500 animate-pulse"></span>
      <span>AI Voice Partner · {{ persona }}</span>
    </div>

    <!-- Title & Context -->
    <h1 class="text-3xl sm:text-4xl font-extrabold text-slate-900 tracking-tight mb-2.5">
      Practice with {{ persona }}
    </h1>
    <p class="text-sm sm:text-base text-slate-500 font-normal max-w-sm mb-7 leading-relaxed">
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

    <!-- Action Row: Start Button + Settings Icon -->
    <div class="flex items-center space-x-3">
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

      <!-- Welcome Settings Trigger -->
      <button
        id="welcomeSettingsBtn"
        type="button"
        class="p-3.5 rounded-2xl bg-white hover:bg-slate-50 text-slate-600 border border-slate-200/90 shadow-xs transition cursor-pointer"
        aria-label="Session Settings"
        title="Session Settings"
        @click="emit('toggle-settings')"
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
          <path
            d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"
          ></path>
          <circle cx="12" cy="12" r="3"></circle>
        </svg>
      </button>
    </div>
  </div>
</template>
