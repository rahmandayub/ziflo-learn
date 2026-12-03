<script setup lang="ts">
import { useLiveSession } from '~/composables/useLiveSession'
import { accentLabelFor } from '~/utils/tutorCatalog'
import { t } from '~/utils/i18n'

const props = withDefaults(
  defineProps<{
    persona?: string
  }>(),
  {
    persona: 'Maya',
  }
)

const targetLanguage = defineModel<string>('targetLanguage', { default: 'English' })
const userLevel = defineModel<string>('userLevel', { default: 'Intermediate' })

const emit = defineEmits<{
  (e: 'start', topic?: string): void
}>()

const { toggleSettings, accent } = useLiveSession()

const starters = [
  { label: 'Order coffee', emoji: '☕', highlight: false },
  { label: 'Job interview', emoji: '💼', highlight: false },
  { label: 'Weekend story', emoji: '🌴', highlight: false },
  { label: 'Light debate', emoji: '💡', highlight: false },
  { label: 'Travel plans', emoji: '✈️', highlight: false },
  { label: 'Surprise me', emoji: '🎲', highlight: true },
] as const

const onSelectTopic = (topic: string) => {
  // "Surprise me" hands the topic choice fully to Gemini: emit without a
  // topic so the backend runs in surprise mode instead of a literal topic.
  if (topic.trim().toLowerCase() === 'surprise me') {
    emit('start')
    return
  }
  emit('start', topic)
}
</script>

<template>
  <div class="welcome-root h-full flex-1 min-h-0 max-h-full flex flex-col justify-between w-full select-none px-6 py-5 sm:px-12 sm:py-6 overflow-hidden overscroll-none">
    <!-- Top Navigation Row: Ziflo Brand Logo + Profile entry -->
    <header class="welcome-header w-full flex items-center justify-between shrink-0">
      <div class="flex items-center space-x-2.5">
        <img
          src="/ziflo-mark.svg"
          alt="Ziflo mark"
          class="w-7 h-7 sm:w-8 sm:h-8 object-contain"
        />
        <span class="text-xl sm:text-2xl font-extrabold tracking-tight text-ink">Ziflo</span>
      </div>
      <!-- Profile / account configuration: the TopNav gear is hidden on the
           greeting screen, so this is the only entry to /settings before a
           session starts (account, password, learning profile, API key). -->
      <NuxtLink
        id="welcomeProfileBtn"
        to="/settings"
        class="w-11 h-11 rounded-full border border-border bg-white hover:bg-slate-50 text-ink-muted hover:text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20 shrink-0"
        :title="t('settings.title')"
        :aria-label="t('settings.title')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <circle cx="12" cy="12" r="3"></circle>
          <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.6 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.6a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"></path>
        </svg>
      </NuxtLink>
    </header>

    <!-- Center Hero Section -->
    <main class="welcome-hero w-full max-w-2xl mx-auto flex-1 min-h-0 flex flex-col items-center justify-center text-center my-auto pt-2 pb-1 overflow-hidden">
      <!-- Radiating Concentric Rings & Kai Hero Avatar -->
      <div class="welcome-avatar-wrap relative flex items-center justify-center mb-4 shrink-0">
        <!-- Outer Concentric Ring -->
        <div class="welcome-ring-outer w-52 h-52 sm:w-60 sm:h-60 rounded-full border border-coral/15 flex items-center justify-center absolute pointer-events-none">
          <!-- Subtle decorative radial aura -->
          <div class="w-full h-full rounded-full bg-radial from-coral/[0.12] via-coral/[0.04] to-transparent"></div>
        </div>

        <!-- Inner Concentric Ring -->
        <div class="welcome-ring-inner w-40 h-40 sm:w-48 sm:h-48 rounded-full border border-coral/20 flex items-center justify-center absolute pointer-events-none"></div>

        <!-- Upper-Right Cheerful Accent Marks (\\\ in coral) -->
        <div class="absolute -top-1 right-2 sm:right-3 flex space-x-1 pointer-events-none select-none">
          <span class="w-1.5 h-4 sm:h-5 bg-coral/80 rounded-full rotate-[28deg]"></span>
          <span class="w-1.5 h-4 sm:h-5 bg-coral/80 rounded-full rotate-[28deg] translate-y-0.5"></span>
          <span class="w-1.5 h-4 sm:h-5 bg-coral/80 rounded-full rotate-[28deg] translate-y-1"></span>
        </div>

        <!-- Ziflo Mascot Hero Button -->
        <button
          type="button"
          class="welcome-avatar-btn relative z-10 w-32 h-32 sm:w-36 sm:h-36 rounded-full overflow-hidden transition transform hover:scale-[1.02] active:scale-[0.98] cursor-pointer focus:outline-none focus:ring-4 focus:ring-coral/25"
          :aria-label="`Start talking with ${persona}`"
          @click="emit('start')"
        >
          <img
            src="/kai-avatar.png"
            alt="Ziflo mascot"
            class="w-full h-full object-cover select-none pointer-events-none"
          />
        </button>

        <!-- Overlaid "Tap to start" Pill -->
        <div class="absolute -bottom-3 z-20 whitespace-nowrap">
          <button
            id="startSessionBtn"
            type="button"
            class="inline-flex items-center space-x-1.5 px-3.5 py-1.5 rounded-full bg-white hover:bg-slate-50 text-ink text-xs sm:text-[13px] font-semibold border border-border shadow-2xs transition transform hover:scale-105 active:scale-95 cursor-pointer whitespace-nowrap select-none"
            @click="emit('start')"
          >
            <!-- Coral mic icon -->
            <svg
              class="w-3.5 h-3.5 text-coral shrink-0"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
              <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
              <line x1="12" x2="12" y1="19" y2="22"></line>
            </svg>
            <span class="whitespace-nowrap inline-block">Tap to start</span>
          </button>
        </div>
      </div>

      <!-- Headline in Editorial Serif Typography -->
      <h1 class="welcome-headline font-display text-2xl sm:text-3xl md:text-[38px] font-bold text-ink tracking-tight leading-[1.10] mt-4 mb-5 shrink-0">
        Hey, I'm {{ persona }}.
        <span class="block font-bold mt-0.5">What do you want to talk about?</span>
      </h1>

      <!-- 6 Conversation Starter Chips (3 columns x 2 rows on desktop, 2 columns on mobile) -->
      <div class="welcome-starters grid grid-cols-2 sm:grid-cols-3 gap-2.5 sm:gap-3 w-full max-w-xl px-2 mb-4 shrink-0">
        <button
          v-for="starter in starters"
          :key="starter.label"
          type="button"
          class="flex items-center justify-center space-x-1.5 py-2 sm:py-2.5 px-3 sm:px-4 rounded-full text-xs sm:text-[13px] transition transform active:scale-95 cursor-pointer shadow-2xs border"
          :class="starter.highlight
            ? 'bg-yellow hover:bg-[#fedb6b] border-[#f5d462] text-ink font-semibold'
            : 'bg-white hover:bg-slate-50 border-border text-ink font-medium'"
          @click="onSelectTopic(starter.label)"
        >
          <span class="text-sm select-none">{{ starter.emoji }}</span>
          <span class="truncate">{{ starter.label }}</span>
        </button>
      </div>

      <!-- Current Practice Language and Level Row -->
      <button
        id="languageLevelBtn"
        type="button"
        class="welcome-lang inline-flex items-center space-x-1.5 text-ink-muted hover:text-ink text-xs font-medium transition cursor-pointer py-1 px-3 rounded-full hover:bg-black/5 shrink-0"
        @click="toggleSettings"
      >
        <svg
          class="w-3.5 h-3.5 stroke-[2]"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"></path>
          <path d="m15 5 4 4"></path>
        </svg>
        <span>{{ targetLanguage }} · {{ accentLabelFor(targetLanguage, accent) }} · {{ persona }} · {{ userLevel }}</span>
      </button>
    </main>

    <!-- Quiet subtle spacer at bottom for visual symmetry -->
    <div class="welcome-spacer h-3 shrink-0 pointer-events-none"></div>
  </div>
</template>

<style scoped>
/* Short viewports (phones with browser chrome, landscape): compress the hero
   so the whole welcome screen still fits exactly one viewport with no scroll.
   Width breakpoints (sm:) stay untouched; only vertical rhythm shrinks here. */
@media (max-height: 740px) {
  .welcome-root {
    padding-top: 0.75rem;
    padding-bottom: 0.75rem;
  }
  .welcome-avatar-wrap {
    margin-bottom: 0.5rem;
  }
  .welcome-ring-outer {
    width: 9rem;
    height: 9rem;
  }
  .welcome-ring-inner {
    width: 7rem;
    height: 7rem;
  }
  .welcome-avatar-btn {
    width: 6rem;
    height: 6rem;
  }
  .welcome-headline {
    font-size: 1.3rem;
    line-height: 1.15;
    margin-top: 0.6rem;
    margin-bottom: 0.6rem;
  }
  .welcome-starters {
    gap: 0.45rem;
    margin-bottom: 0.5rem;
  }
  .welcome-spacer {
    height: 0.25rem;
  }
}

@media (max-height: 600px) {
  .welcome-ring-outer {
    width: 7.5rem;
    height: 7.5rem;
  }
  .welcome-ring-inner {
    width: 5.75rem;
    height: 5.75rem;
  }
  .welcome-avatar-btn {
    width: 5rem;
    height: 5rem;
  }
  .welcome-headline {
    font-size: 1.15rem;
    margin-top: 0.5rem;
    margin-bottom: 0.5rem;
  }
  .welcome-hero {
    padding-top: 0;
    padding-bottom: 0;
  }
}
</style>
