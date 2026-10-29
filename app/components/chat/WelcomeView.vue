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
  (e: 'start', topic?: string): void
  (e: 'toggle-settings'): void
}>()

const starters = [
  { label: 'Order coffee', emoji: '☕', highlight: false },
  { label: 'Job interview', emoji: '💼', highlight: false },
  { label: 'Weekend story', emoji: '🌴', highlight: false },
  { label: 'Light debate', emoji: '💡', highlight: false },
  { label: 'Travel plans', emoji: '✈️', highlight: false },
  { label: 'Surprise me', emoji: '🎲', highlight: true },
] as const

const onSelectTopic = (topic: string) => {
  emit('start', topic)
}
</script>

<template>
  <div class="h-full flex-1 flex flex-col justify-between w-full select-none px-6 py-5 sm:px-12 sm:py-6 overflow-hidden">
    <!-- Top Navigation Row: Ziflo Brand Logo & Settings Gear -->
    <header class="w-full flex items-center justify-between shrink-0">
      <div class="flex items-center space-x-2.5">
        <img
          src="/ziflo-mark.svg"
          alt="Ziflo mark"
          class="w-7 h-7 sm:w-8 sm:h-8 object-contain"
        />
        <span class="text-xl sm:text-2xl font-extrabold tracking-tight text-ink">Ziflo</span>
      </div>

      <button
        id="welcomeSettingsBtn"
        type="button"
        class="w-9 h-9 sm:w-10 sm:h-10 rounded-full border border-border/80 bg-white/60 hover:bg-white text-ink/75 hover:text-ink flex items-center justify-center transition shadow-2xs cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/20"
        aria-label="Settings"
        title="Settings"
        @click="emit('toggle-settings')"
      >
        <svg
          class="w-4 h-4 sm:w-5 sm:h-5 stroke-[1.75]"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path
            d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"
          ></path>
          <circle cx="12" cy="12" r="3"></circle>
        </svg>
      </button>
    </header>

    <!-- Center Hero Section -->
    <main class="w-full max-w-2xl mx-auto flex flex-col items-center justify-center text-center my-auto pt-2 pb-1">
      <!-- Radiating Concentric Rings & Kai Hero Avatar -->
      <div class="relative flex items-center justify-center mb-4">
        <!-- Outer Concentric Ring -->
        <div class="w-52 h-52 sm:w-60 sm:h-60 rounded-full border border-coral/15 flex items-center justify-center absolute pointer-events-none">
          <!-- Subtle decorative radial aura -->
          <div class="w-full h-full rounded-full bg-radial from-coral/[0.12] via-coral/[0.04] to-transparent"></div>
        </div>

        <!-- Inner Concentric Ring -->
        <div class="w-40 h-40 sm:w-48 sm:h-48 rounded-full border border-coral/20 flex items-center justify-center absolute pointer-events-none"></div>

        <!-- Upper-Right Cheerful Accent Marks (\\\ in coral) -->
        <div class="absolute -top-1 right-2 sm:right-3 flex space-x-1 pointer-events-none select-none">
          <span class="w-1.5 h-4 sm:h-5 bg-coral/80 rounded-full rotate-[28deg]"></span>
          <span class="w-1.5 h-4 sm:h-5 bg-coral/80 rounded-full rotate-[28deg] translate-y-0.5"></span>
          <span class="w-1.5 h-4 sm:h-5 bg-coral/80 rounded-full rotate-[28deg] translate-y-1"></span>
        </div>

        <!-- Kai Avatar Hero Button -->
        <button
          type="button"
          class="relative z-10 w-32 h-32 sm:w-36 sm:h-36 rounded-full overflow-hidden transition transform hover:scale-[1.02] active:scale-[0.98] cursor-pointer focus:outline-none focus:ring-4 focus:ring-coral/25"
          aria-label="Start talking with Kai"
          @click="emit('start')"
        >
          <img
            src="/kai-avatar.png"
            alt="Kai Avatar"
            class="w-full h-full object-cover select-none pointer-events-none"
          />
        </button>

        <!-- Overlaid "Tap Kai to start" Pill -->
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
            <span class="whitespace-nowrap inline-block">Tap Kai to start</span>
          </button>
        </div>
      </div>

      <!-- Headline in Editorial Serif Typography -->
      <h1 class="font-display text-2xl sm:text-3xl md:text-[38px] font-bold text-ink tracking-tight leading-[1.10] mt-4 mb-5">
        Hey, I'm {{ persona }}.
        <span class="block font-bold mt-0.5">What do you want to talk about?</span>
      </h1>

      <!-- 6 Conversation Starter Chips (3 columns x 2 rows on desktop, 2 columns on mobile) -->
      <div class="grid grid-cols-2 sm:grid-cols-3 gap-2.5 sm:gap-3 w-full max-w-xl px-2 mb-4">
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
        class="inline-flex items-center space-x-1.5 text-ink-muted hover:text-ink text-xs font-medium transition cursor-pointer py-1 px-3 rounded-full hover:bg-black/5"
        @click="emit('toggle-settings')"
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
        <span>{{ targetLanguage }} · {{ userLevel }}</span>
      </button>
    </main>

    <!-- Quiet subtle spacer at bottom for visual symmetry -->
    <div class="h-3 shrink-0 pointer-events-none"></div>
  </div>
</template>
