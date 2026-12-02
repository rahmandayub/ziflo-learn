<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import type { MicMode, TalkTrigger } from '~/composables/useLiveSession'
import { useAuth } from '~/composables/useAuth'
import { t } from '~/utils/i18n'
import { micModeDescription } from '~/utils/micModePreference'
import {
  fullPreferences,
  hydratedPreferenceValues,
  userIDFromAuth,
  writePreferences,
} from '~/utils/authStorage'
import ModeSwitcher from './ModeSwitcher.vue'
import InterruptToggle from './InterruptToggle.vue'
import ApiKeyPanel from '~/components/settings/ApiKeyPanel.vue'

const props = withDefaults(
  defineProps<{
    disabled?: boolean
    minimal?: boolean
  }>(),
  {
    disabled: false,
    minimal: false,
  }
)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open-saved'): void
}>()

const targetLanguage = defineModel<string>('targetLanguage', { default: 'English' })
const userLevel = defineModel<string>('userLevel', { default: 'Intermediate' })
const noiseThreshold = defineModel<number>('noiseThreshold', { default: 0.01 })
const persona = defineModel<string>('persona', { default: 'Kai' })
const voice = defineModel<string>('voice', { default: 'Aoede' })
const styleSuggestions = defineModel<boolean>('styleSuggestions', { default: false })

// Live controls: applied instantly mid-call (store reads them live per chunk).
const micMode = defineModel<MicMode>('micMode', { default: 'push_to_talk' })
const talkTrigger = defineModel<TalkTrigger>('talkTrigger', { default: 'hold' })
const allowInterruption = defineModel<boolean>('allowInterruption', { default: true })
const isMuted = defineModel<boolean>('isMuted', { default: false })

// Spells out what the selected speech mode actually does, so hands-free vs
// push-to-talk is a visible trade-off rather than an unexplained toggle.
const micModeHelp = computed(() => micModeDescription(micMode.value))

const GEMINI_VOICES = ['Aoede', 'Charon', 'Fenrir', 'Kore', 'Puck'] as const
const PERSONAS = ['Kai', 'Elena', 'Kenji'] as const

// All five settings are next-call-only (sent as WS query params on startCall).
// Normalize legacy stored values (e.g. OpenAI voice names from older builds).
if (!PERSONAS.includes(persona.value as (typeof PERSONAS)[number])) persona.value = 'Kai'
if (!GEMINI_VOICES.includes(voice.value as (typeof GEMINI_VOICES)[number])) voice.value = 'Aoede'

const auth = useAuth()

// Reinitialize ALL five fields whenever the account changes — not just the
// fields the server happens to supply. /auth/me prefs for a new user may be
// empty; leaving the previous user's strings in these refs would PUT them to
// the new account on the next edit (cross-user preference bleed).
watch(
  () => [auth.state.value, userIDFromAuth(auth.user.value), auth.preferences.value] as const,
  ([state]) => {
    if (state !== 'ready') return
    const uid = userIDFromAuth(auth.user.value)
    if (!uid) return
    const values = hydratedPreferenceValues(uid, auth.preferences.value)
    targetLanguage.value = values.targetLanguage
    userLevel.value = values.userLevel
    voice.value = values.voice
    persona.value = values.persona
    styleSuggestions.value = values.styleSuggestions
    if (!PERSONAS.includes(persona.value as (typeof PERSONAS)[number])) persona.value = 'Kai'
    if (!GEMINI_VOICES.includes(voice.value as (typeof GEMINI_VOICES)[number])) voice.value = 'Aoede'
  },
  { immediate: true }
)

const currentPreferenceValues = () => ({
  targetLanguage: targetLanguage.value,
  userLevel: userLevel.value,
  voice: voice.value,
  persona: persona.value,
  styleSuggestions: styleSuggestions.value,
})

// PUT the FULL preferences object (never a partial patch) on user changes and
// mirror it to the per-user cache. Skip the echo caused by server hydration.
watch([targetLanguage, userLevel, voice, persona, styleSuggestions], () => {
  if (auth.state.value !== 'ready') return
  const full = fullPreferences(currentPreferenceValues())
  const server = auth.preferences.value
  if (
    full.target_language === server.target_language &&
    full.level === server.level &&
    full.voice === server.voice &&
    full.persona === server.persona &&
    full.style_suggestions === server.style_suggestions
  ) {
    return
  }
  const uid = userIDFromAuth(auth.user.value)
  if (uid) writePreferences(uid, full)
  void auth.updatePreferences(full)
})

const onKeydown = (e: KeyboardEvent) => {
  if (e.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})

const selectClass =
  'bg-slate-50 border border-slate-200 rounded-xl px-3 py-1.5 font-medium text-slate-700 text-xs focus:ring-2 focus:ring-blue-500 outline-none'

// --- Bottom-sheet drag to close (same gesture as the Live Notes sheet) --------
// Drag handle: grabber + header row (touch-none zones). A decisive down flick
// closes in one motion; small wobbles snap back. Content scrolls natively.
const sheetDragY = ref(0)
const sheetDragging = ref(false)
let sheetDragStartY: number | null = null
let sheetDragLastY: number | null = null
let sheetDragStartTime = 0

const onSheetDragStart = (e: TouchEvent) => {
  const t = e.touches[0]
  sheetDragStartY = t ? t.clientY : null
  sheetDragLastY = sheetDragStartY
  sheetDragStartTime = Date.now()
  sheetDragging.value = true
  sheetDragY.value = 0
}
const onSheetDragMove = (e: TouchEvent) => {
  if (sheetDragStartY === null) return
  const t = e.touches[0]
  if (!t) return
  sheetDragLastY = t.clientY
  // Down-only follow: the sheet never lifts off the bottom edge.
  sheetDragY.value = Math.max(0, Math.min(600, t.clientY - sheetDragStartY))
}
const snapSettingsSheet = () => {
  if (!sheetDragging.value) return
  sheetDragging.value = false
  const dy = sheetDragY.value
  const dt = Math.max(1, Date.now() - sheetDragStartTime)
  const velocity = ((sheetDragLastY ?? sheetDragStartY ?? 0) - (sheetDragStartY ?? 0)) / (dt / 1000)
  sheetDragY.value = 0
  sheetDragStartY = null
  sheetDragLastY = null
  sheetDragStartTime = 0
  // Decisive down (distance or flick velocity) closes; otherwise snap back.
  if (dy > 100 || (dy > 40 && velocity > 500)) {
    emit('close')
  }
}
</script>

<template>
  <div
    id="settingsPopover"
    role="dialog"
    aria-modal="true"
    :aria-label="props.minimal ? 'Practice setup' : 'Session Settings'"
    class="settings-sheet fixed inset-x-0 bottom-0 z-50 mx-auto w-full sm:max-w-md flex flex-col overflow-hidden rounded-t-3xl border border-border bg-white shadow-2xl pb-[max(0.75rem,env(safe-area-inset-bottom))] max-h-[85dvh]"
    :style="sheetDragging && sheetDragY > 0 ? { transform: `translateY(${sheetDragY}px)` } : {}"
  >
    <!-- Grabber: drag handle, same affordance as the Live Notes sheet -->
    <div
      class="shrink-0 pt-2.5 pb-1 flex justify-center touch-none grabber cursor-grab active:cursor-grabbing"
      aria-hidden="true"
      @touchstart="onSheetDragStart"
      @touchmove="onSheetDragMove"
      @touchend="snapSettingsSheet"
      @touchcancel="snapSettingsSheet"
    >
      <span class="h-1.5 w-12 rounded-full bg-border"></span>
    </div>

    <div
      class="shrink-0 px-5 flex items-center justify-between touch-none"
      :class="props.minimal ? 'pb-2' : 'pb-4 border-b border-slate-100'"
      @touchstart="onSheetDragStart"
      @touchmove="onSheetDragMove"
      @touchend="snapSettingsSheet"
      @touchcancel="snapSettingsSheet"
    >
      <h3
        :class="props.minimal ? 'text-sm font-semibold text-ink' : 'text-base font-bold text-slate-800'"
      >
        {{ props.minimal ? 'Practice setup' : 'Session Settings' }}
      </h3>
      <button
        id="closeSettingsBtn"
        class="w-11 h-11 -mr-2 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 flex items-center justify-center transition focus:outline-none focus:ring-2 focus:ring-coral/40"
        aria-label="Close settings"
        @touchstart.stop
        @touchend.stop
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

    <div class="flex-1 min-h-0 overflow-y-auto overscroll-contain px-5 pb-5 text-sm" :class="props.minimal ? 'space-y-2 pt-2' : 'space-y-4 pt-4'">
      <!-- Live controls: work mid-call, never disabled (hidden on welcome) -->
      <p v-if="!props.minimal" class="text-[11px] font-semibold tracking-wider uppercase text-slate-400">Live · applies instantly</p>
      <ModeSwitcher v-if="!props.minimal" v-model:micMode="micMode" />
      <p v-if="!props.minimal" class="text-[11px] text-slate-600 leading-snug px-0.5">
        {{ micModeHelp }}
      </p>

      <!-- Mic mode (gesture): only meaningful for push-to-talk -->
      <div v-if="!props.minimal && micMode === 'push_to_talk'" class="space-y-1.5">
        <p class="text-xs font-semibold text-slate-700">Mic mode</p>
        <div
          class="w-full bg-slate-200/80 p-1 rounded-2xl flex items-center space-x-1 text-xs font-semibold"
          role="radiogroup"
          aria-label="Mic mode"
        >
          <button
            id="talkHoldBtn"
            type="button"
            role="radio"
            :aria-checked="talkTrigger === 'hold'"
            class="flex-1 flex items-center justify-center space-x-1.5 px-3.5 py-1.5 rounded-xl transition"
            :class="talkTrigger === 'hold' ? 'bg-white text-blue-600 shadow-sm' : 'text-slate-600 hover:text-slate-900'"
            title="Hold the mic or Space, release to send"
            @click="talkTrigger = 'hold'"
          >
            <svg class="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
              <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
              <line x1="12" x2="12" y1="19" y2="22"></line>
            </svg>
            <span>Hold to talk</span>
          </button>

          <button
            id="talkTapBtn"
            type="button"
            role="radio"
            :aria-checked="talkTrigger === 'tap'"
            class="flex-1 flex items-center justify-center space-x-1.5 px-3.5 py-1.5 rounded-xl transition"
            :class="talkTrigger === 'tap' ? 'bg-white text-blue-600 shadow-sm' : 'text-slate-600 hover:text-slate-900'"
            title="Tap once to start, tap again to send (Space toggles too)"
            @click="talkTrigger = 'tap'"
          >
            <svg class="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M9 11V4a2 2 0 0 1 4 0v7"></path>
              <path d="M13 11V6a2 2 0 0 1 4 0v9a6 6 0 0 1-6 6h-1a6 6 0 0 1-5.2-3L3 15a2 2 0 0 1 3.4-2.1L9 16"></path>
            </svg>
            <span>Tap to talk</span>
          </button>
        </div>
        <p class="text-[11px] text-slate-500">
          {{
            talkTrigger === 'tap'
              ? 'Tap the mic or press Space to start, tap again to send. Stops on its own after 4s of silence.'
              : 'Hold the mic or Space while you speak, release to send.'
          }}
        </p>
      </div>

      <!-- BYOK key + Level live in /settings (single home for account-level
           config). Minimal (welcome) mode links there instead of duplicating
           the panels, so the keyless tap still has a one-tap fix. -->
      <ApiKeyPanel v-if="!props.minimal" />
      <NuxtLink
        v-if="props.minimal"
        id="practiceSetupSettingsLink"
        to="/settings"
        class="w-full py-2.5 px-3 rounded-xl border border-border bg-slate-50 hover:bg-slate-100 text-ink text-xs font-semibold flex items-center justify-between transition cursor-pointer"
        @click="emit('close')"
      >
        <span>{{ t('practiceSetup.settingsNote') }}</span>
        <span class="text-coral shrink-0 ml-2">{{ t('practiceSetup.openSettings') }} →</span>
      </NuxtLink>

      <InterruptToggle v-if="!props.minimal" v-model:allow-interruption="allowInterruption" />

      <!-- Style suggestions (v2 enhancement, per-user, default OFF) -->
      <label
        for="styleToggle"
        class="w-full bg-white border border-slate-200/90 rounded-2xl px-3.5 py-1.5 flex items-center justify-between space-x-3 text-xs shadow-sm cursor-pointer"
      >
        <div class="flex items-center space-x-2">
          <div>
            <p class="font-semibold text-slate-800 leading-tight">Style suggestions</p>
            <p class="text-[11px] text-slate-500">Uses ~460–660 extra tokens/turn on average (~1,490 per suggestion). Low-tier keys stay on correction-only.</p>
          </div>
        </div>
        <span class="relative inline-flex items-center">
          <input id="styleToggle" v-model="styleSuggestions" type="checkbox" class="sr-only peer" />
          <span
            class="block w-9 h-5 bg-slate-200 peer-focus-visible:ring-2 peer-focus-visible:ring-blue-500 peer-focus-visible:ring-offset-2 rounded-full peer-checked:bg-emerald-600 relative transition after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:after:translate-x-full"
            aria-hidden="true"
          ></span>
        </span>
      </label>

      <!-- Mute microphone (live, hidden on welcome) -->
      <label
        v-if="!props.minimal"
        for="muteToggle"
        class="w-full bg-white border border-slate-200/90 rounded-2xl px-3.5 py-1.5 flex items-center justify-between space-x-3 text-xs shadow-sm cursor-pointer"
      >
        <div class="flex items-center space-x-2">
          <svg
            class="w-4 h-4 text-rose-500"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <line x1="2" x2="22" y1="2" y2="22"></line>
            <path d="M18.89 13.23A7.12 7.12 0 0 0 19 12v-2"></path>
            <path d="M5 10v2a7 7 0 0 0 12 5"></path>
            <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 5.74 1.32"></path>
          </svg>
          <div>
            <p class="font-semibold text-slate-800 leading-tight">Mute microphone</p>
            <p class="text-[11px] text-slate-500">Block mic input · live</p>
          </div>
        </div>
        <span class="relative inline-flex items-center">
          <input id="muteToggle" v-model="isMuted" type="checkbox" class="sr-only peer" />
          <span
            class="block w-9 h-5 bg-slate-200 peer-focus-visible:ring-2 peer-focus-visible:ring-blue-500 peer-focus-visible:ring-offset-2 rounded-full peer-checked:bg-rose-600 relative transition after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:after:translate-x-full"
            aria-hidden="true"
          ></span>
        </span>
      </label>

      <!-- Mic Sensitivity (live; PTT barge-in + open-mic gate, hidden on welcome) -->
      <div v-if="!props.minimal && micMode !== 'text'" class="flex items-center justify-between">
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
            <p class="text-xs text-slate-400">Noise gate · live</p>
          </div>
        </div>
        <div class="flex items-center space-x-2">
          <input
            v-model.number="noiseThreshold"
            type="range"
            min="0.005"
            max="0.05"
            step="0.001"
            aria-label="Mic sensitivity"
          />
          <span class="text-xs font-mono text-slate-500 w-12 text-right">{{
            Number(noiseThreshold).toFixed(3)
          }}</span>
        </div>
      </div>

      <div v-if="!props.minimal" class="border-t border-slate-100"></div>
      <p v-if="!props.minimal" class="text-[11px] font-semibold tracking-wider uppercase text-slate-400">Next call</p>
      <p v-if="props.disabled" class="text-xs text-amber-700 bg-amber-50 border border-amber-200 rounded-xl px-3 py-2">
        Call in progress — changes apply to your next call.
      </p>
      <!-- AI Tutor Persona (wired, next-call-only, hidden on welcome) -->
      <div v-if="!props.minimal" class="flex items-center justify-between">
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


      <!-- Difficulty (full mode only: Level lives in /settings) -->
      <div v-if="!props.minimal" class="flex items-center justify-between">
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

      <!-- Voice (wired, next-call-only; Gemini Live prebuilt voices, hidden on welcome) -->
      <div v-if="!props.minimal" class="flex items-center justify-between">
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

      <!-- Saved Corrections Action -->
      <div class="pt-3 border-t border-slate-100">
        <button
          id="popoverSavedBtn"
          type="button"
          class="w-full py-2.5 px-3 rounded-xl border border-border bg-slate-50 hover:bg-slate-100 text-ink text-xs font-semibold flex items-center justify-between transition cursor-pointer"
          @click="emit('open-saved')"
        >
          <div class="flex items-center space-x-2">
            <span class="text-coral">🔖</span>
            <span>Saved Corrections</span>
          </div>
          <span class="text-xs text-ink-muted">View all →</span>
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* Slide up from the bottom edge on open, like the Live Notes sheet. */
.settings-sheet {
  animation: settings-sheet-up 0.28s cubic-bezier(0.32, 0.72, 0.35, 1);
}
@keyframes settings-sheet-up {
  from {
    transform: translateY(48px);
    opacity: 0.6;
  }
  to {
    transform: translateY(0);
    opacity: 1;
  }
}

/* Reduced motion: sheet appears instantly, no spring. */
@media (prefers-reduced-motion: reduce) {
  .settings-sheet {
    animation: none;
  }
}
</style>
