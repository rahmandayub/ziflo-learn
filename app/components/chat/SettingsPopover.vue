<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

const props = withDefaults(
  defineProps<{
    disabled?: boolean
    micMode?: string
  }>(),
  {
    disabled: false,
    micMode: 'push_to_talk',
  }
)

const emit = defineEmits<{
  (e: 'close'): void
}>()

const targetLanguage = defineModel<string>('targetLanguage', { default: 'English' })
const userLevel = defineModel<string>('userLevel', { default: 'Intermediate' })
const noiseThreshold = defineModel<number>('noiseThreshold', { default: 0.01 })
const persona = defineModel<string>('persona', { default: 'Kai' })
const voice = defineModel<string>('voice', { default: 'Aoede' })

const GEMINI_VOICES = ['Aoede', 'Charon', 'Fenrir', 'Kore', 'Puck'] as const
const PERSONAS = ['Kai', 'Elena', 'Kenji'] as const

// All five settings are next-call-only (sent as WS query params on startCall).
// Normalize legacy stored values (e.g. OpenAI voice names from older builds).
if (!PERSONAS.includes(persona.value as (typeof PERSONAS)[number])) persona.value = 'Kai'
if (!GEMINI_VOICES.includes(voice.value as (typeof GEMINI_VOICES)[number])) voice.value = 'Aoede'

const rootEl = ref<HTMLElement | null>(null)

const onDocumentClick = (e: MouseEvent) => {
  if (!rootEl.value) return
  if (!rootEl.value.contains(e.target as Node)) {
    emit('close')
  }
}

const onKeydown = (e: KeyboardEvent) => {
  if (e.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => {
  document.addEventListener('click', onDocumentClick)
  document.addEventListener('keydown', onKeydown)
})

onUnmounted(() => {
  document.removeEventListener('click', onDocumentClick)
  document.removeEventListener('keydown', onKeydown)
})

const selectClass =
  'bg-slate-50 border border-slate-200 rounded-xl px-3 py-1.5 font-medium text-slate-700 text-xs focus:ring-2 focus:ring-blue-500 outline-none'
</script>

<template>
  <div
    id="settingsPopover"
    ref="rootEl"
    role="dialog"
    aria-modal="false"
    aria-label="Session Settings"
    class="absolute right-0 top-14 w-80 sm:w-96 max-h-[80vh] overflow-y-auto bg-white rounded-2xl shadow-2xl border border-slate-200 p-5 z-50 transition-all duration-200"
  >
    <div class="flex items-center justify-between pb-4 border-b border-slate-100">
      <h3 class="text-base font-bold text-slate-800">Session Settings</h3>
      <button
        id="closeSettingsBtn"
        class="p-1 rounded-lg hover:bg-slate-100 text-slate-400 hover:text-slate-600 transition"
        aria-label="Close settings"
        @click="emit('close')"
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
          <path d="M18 6 6 18"></path>
          <path d="m6 6 12 12"></path>
        </svg>
      </button>
    </div>

    <div class="space-y-4 py-4 text-sm">
      <p v-if="props.disabled" class="text-xs text-amber-700 bg-amber-50 border border-amber-200 rounded-xl px-3 py-2">
        Call in progress — changes apply to your next call.
      </p>
      <!-- AI Tutor Persona (wired, next-call-only) -->
      <div class="flex items-center justify-between">
        <div class="flex items-center space-x-3">
          <div class="p-2 bg-blue-50 text-blue-600 rounded-lg">
            <svg
              class="w-4 h-4"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"></path>
              <circle cx="12" cy="7" r="4"></circle>
            </svg>
          </div>
          <div>
            <p class="font-medium text-slate-700">AI Tutor</p>
            <p class="text-xs text-slate-500">Choose persona · next call</p>
          </div>
        </div>
        <select v-model="persona" :class="[selectClass, { 'opacity-50': props.disabled }]" :disabled="props.disabled" title="Applies on next call">
          <option v-for="p in PERSONAS" :key="p" :value="p">{{ p }}</option>
        </select>
      </div>

      <!-- Language (wired, next-call-only) -->
      <div class="flex items-center justify-between">
        <div class="flex items-center space-x-3">
          <div class="p-2 bg-sky-50 text-sky-600 rounded-lg">
            <svg
              class="w-4 h-4"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <circle cx="12" cy="12" r="10"></circle>
              <path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"></path>
              <path d="M2 12h20"></path>
            </svg>
          </div>
          <div>
            <p class="font-medium text-slate-700">Language</p>
            <p class="text-xs text-slate-500">Target language · next call</p>
          </div>
        </div>
        <select
          v-model="targetLanguage"
          :class="[selectClass, { 'opacity-50': props.disabled }]"
          :disabled="props.disabled"
          title="Applies on next call"
        >
          <option>English</option>
          <option>Japanese</option>
          <option>Spanish</option>
          <option>French</option>
          <option>German</option>
          <option>Mandarin Chinese</option>
        </select>
      </div>

      <!-- Difficulty (wired, next-call-only) -->
      <div class="flex items-center justify-between">
        <div class="flex items-center space-x-3">
          <div class="p-2 bg-indigo-50 text-indigo-600 rounded-lg">
            <svg
              class="w-4 h-4"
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
          </div>
          <div>
            <p class="font-medium text-slate-700">Difficulty</p>
            <p class="text-xs text-slate-500">Target proficiency · next call</p>
          </div>
        </div>
        <select
          v-model="userLevel"
          :class="[selectClass, { 'opacity-50': props.disabled }]"
          :disabled="props.disabled"
          title="Applies on next call"
        >
          <option value="Beginner">Beginner (A1 - A2)</option>
          <option value="Intermediate">Intermediate (B1 - B2)</option>
          <option value="Advanced">Advanced (C1 - C2)</option>
        </select>
      </div>

      <!-- Voice (wired, next-call-only; Gemini Live prebuilt voices) -->
      <div class="flex items-center justify-between">
        <div class="flex items-center space-x-3">
          <div class="p-2 bg-teal-50 text-teal-600 rounded-lg">
            <svg
              class="w-4 h-4"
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
          </div>
          <div>
            <p class="font-medium text-slate-700">Voice</p>
            <p class="text-xs text-slate-500">Gemini voice · next call</p>
          </div>
        </div>
        <select v-model="voice" :class="[selectClass, { 'opacity-50': props.disabled }]" :disabled="props.disabled" title="Applies on next call">
          <option v-for="v in GEMINI_VOICES" :key="v" :value="v">{{ v }}</option>
        </select>
      </div>

      <!-- Mic Sensitivity (open-mic only) -->
      <div v-if="props.micMode === 'open_mic'" class="flex items-center justify-between">
        <div class="flex items-center space-x-3">
          <div class="p-2 bg-amber-50 text-amber-600 rounded-lg">
            <svg
              class="w-4 h-4"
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
          </div>
          <div>
            <p class="font-medium text-slate-700">Mic Sensitivity</p>
            <p class="text-xs text-slate-400">Open-mic noise gate</p>
          </div>
        </div>
        <div class="flex items-center space-x-2">
          <input
            v-model.number="noiseThreshold"
            type="range"
            min="0.005"
            max="0.05"
            step="0.001"
            :disabled="props.disabled"
            :class="{ 'opacity-50': props.disabled }"
            aria-label="Mic sensitivity"
          />
          <span class="text-xs font-mono text-slate-500 w-12 text-right">{{
            Number(noiseThreshold).toFixed(3)
          }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
