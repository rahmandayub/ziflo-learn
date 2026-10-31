<script setup lang="ts">
import { computed } from 'vue'
import type { HelpSuggestion } from '~/composables/useHelpSuggestions'
import { LEVEL_CONFIGS } from '~/composables/useHelpSuggestions'

const props = defineProps<{
  suggestions: HelpSuggestion[]
  stage: 1 | 2 | 3
  isVisible: boolean
  isRequesting: boolean
  userLevel: string
  tryWithoutHelp: boolean
  activeReadText: string | null
  activeReadTranslation?: string | null
  showIndonesian: boolean
}>()

const emit = defineEmits<{
  (e: 'select-suggestion', suggestion: HelpSuggestion): void
  (e: 'advance-stage'): void
  (e: 'dismiss'): void
  (e: 'toggle-try-without-help'): void
  (e: 'toggle-indonesian'): void
  (e: 'play-audio', text: string): void
  (e: 'manual-trigger'): void
}>()

const levelKey = computed(() =>
  props.userLevel in LEVEL_CONFIGS ? (props.userLevel as keyof typeof LEVEL_CONFIGS) : 'Intermediate'
)
const hasAudio = computed(() => LEVEL_CONFIGS[levelKey.value].hasAudio)
const hasTranslation = computed(() => LEVEL_CONFIGS[levelKey.value].hasTranslation)

const stageLabel = computed(() => {
  if (props.stage === 1) return 'Idea'
  if (props.stage === 2) return 'Starter'
  return 'Example'
})
</script>

<template>
  <div class="w-full flex flex-col items-center pointer-events-auto px-4 select-none">
    <!-- Active suggestion display to say to Kai -->
    <div
      v-if="activeReadText"
      class="mb-2 max-w-xl mx-auto w-full bg-emerald-50 border border-emerald-200 text-ink rounded-2xl px-4 py-2.5 shadow-xs flex items-center justify-between gap-3 animate-fade-in"
      role="region"
      aria-label="Sentence to say to Kai"
      aria-live="polite"
    >
      <div class="flex items-center gap-2 min-w-0">
        <span class="text-base select-none shrink-0" aria-hidden="true">🗣️</span>
        <div class="min-w-0">
          <p class="text-xs uppercase tracking-wider font-bold text-emerald-800">Say this to Kai:</p>
          <p class="text-xs sm:text-sm font-semibold text-ink break-words leading-relaxed">
            "{{ activeReadText }}"
          </p>
          <p
            v-if="showIndonesian && activeReadTranslation"
            class="text-xs text-emerald-900/80 italic mt-0.5 break-words"
          >
            {{ activeReadTranslation }}
          </p>
        </div>
      </div>

      <div class="flex items-center gap-1.5 shrink-0">
        <button
          v-if="hasAudio"
          type="button"
          class="p-1.5 rounded-full text-emerald-800 hover:text-emerald-950 hover:bg-emerald-100/70 transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-emerald-400"
          title="Listen to audio example"
          aria-label="Listen to audio example"
          @click="emit('play-audio', activeReadText)"
        >
          <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon>
            <path d="M15.54 8.46a5 5 0 0 1 0 7.07"></path>
          </svg>
        </button>

        <button
          type="button"
          class="p-1 rounded-full text-ink-muted hover:text-ink hover:bg-black/5 transition cursor-pointer focus:outline-none"
          title="Clear suggestion display"
          aria-label="Clear suggestion display"
          @click="emit('dismiss')"
        >
          <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <line x1="18" y1="6" x2="6" y2="18"></line>
            <line x1="6" y1="6" x2="18" y2="18"></line>
          </svg>
        </button>
      </div>
    </div>

    <!-- Scaffolded Help Chips Container -->
    <div
      v-if="isVisible && suggestions.length > 0"
      class="w-full max-w-2xl mx-auto bg-surface/95 backdrop-blur-xs border border-border/80 rounded-2xl p-2.5 sm:p-3 shadow-md space-y-2 animate-fade-in"
      role="region"
      aria-label="Suggested responses"
      aria-live="polite"
    >
      <div class="flex items-center justify-between text-xs text-ink-muted px-1">
        <div class="flex items-center gap-1.5">
          <span class="text-sm select-none" aria-hidden="true">💡</span>
          <span class="font-bold text-ink">Try saying…</span>
          <span class="text-[11px] font-semibold bg-surface-soft px-1.5 py-0.5 rounded text-ink-muted border border-border/50">
            Stage {{ stage }}: {{ stageLabel }}
          </span>
        </div>

        <div class="flex items-center gap-2">
          <!-- Translation toggle for beginner/intermediate -->
          <button
            v-if="hasTranslation"
            type="button"
            class="text-[11px] font-medium text-ink-muted hover:text-coral transition underline cursor-pointer focus:outline-none"
            @click="emit('toggle-indonesian')"
          >
            {{ showIndonesian ? 'Hide Indonesian' : 'Arti ID' }}
          </button>

          <!-- Dismiss help bar -->
          <button
            type="button"
            class="p-1 rounded text-ink-muted hover:text-ink hover:bg-black/5 transition cursor-pointer focus:outline-none focus:ring-1 focus:ring-coral/40"
            title="Dismiss suggestions"
            aria-label="Dismiss suggestions"
            @click="emit('dismiss')"
          >
            <svg class="w-3.5 h-3.5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <line x1="18" y1="6" x2="6" y2="18"></line>
              <line x1="6" y1="6" x2="18" y2="18"></line>
            </svg>
          </button>
        </div>
      </div>

      <!-- Suggestion chips (Clicking displays suggestion, does NOT auto-send) -->
      <div class="flex flex-wrap items-center gap-2 pt-0.5">
        <button
          v-for="(s, sIdx) in suggestions"
          :key="'sugg-' + sIdx"
          type="button"
          class="px-3 py-1.5 rounded-xl text-xs sm:text-[13px] font-medium bg-canvas hover:bg-coral-soft hover:text-coral hover:border-coral/40 border border-border text-ink transition-all shadow-2xs cursor-pointer flex flex-col items-start gap-0.5 text-left focus:outline-none focus:ring-2 focus:ring-coral/40"
          :title="'Select suggestion: ' + s.text"
          @click="emit('select-suggestion', s)"
        >
          <span class="leading-snug">"{{ s.text }}"</span>
          <span
            v-if="showIndonesian && s.translation_id"
            class="text-[11px] text-ink-muted font-normal block leading-tight italic"
          >
            {{ s.translation_id }}
          </span>
        </button>

        <!-- More help button to advance stage -->
        <button
          v-if="stage < 3"
          type="button"
          class="px-2.5 py-1.5 rounded-full text-xs font-semibold text-coral bg-coral-soft hover:bg-coral hover:text-white transition shadow-2xs cursor-pointer flex items-center gap-1 focus:outline-none focus:ring-2 focus:ring-coral/40"
          title="Get more specific help"
          @click="emit('advance-stage')"
        >
          <span>More help →</span>
        </button>
      </div>

      <!-- Small controls row: Try without help toggle -->
      <div class="flex items-center justify-between pt-1 px-1 border-t border-border/40 text-[11px] text-ink-muted">
        <button
          type="button"
          class="hover:text-ink transition cursor-pointer underline flex items-center gap-1 focus:outline-none"
          :class="tryWithoutHelp ? 'text-coral font-semibold' : ''"
          @click="emit('toggle-try-without-help')"
        >
          <span>{{ tryWithoutHelp ? '✓ Extended silence mode active (+6s)' : 'Try without help (extend timer)' }}</span>
        </button>
      </div>
    </div>

    <!-- Manual "Need help?" chip when help is not currently shown -->
    <div
      v-else-if="!activeReadText"
      class="flex items-center justify-center min-h-[30px]"
    >
      <button
        type="button"
        class="text-xs font-medium text-ink-muted hover:text-coral bg-surface/80 hover:bg-surface px-3 py-1 rounded-full border border-border/60 transition cursor-pointer shadow-2xs flex items-center gap-1.5 focus:outline-none focus:ring-2 focus:ring-coral/40"
        title="Get suggestions or sentence starters"
        @click="emit('manual-trigger')"
      >
        <span class="select-none" aria-hidden="true">💡</span>
        <span>Need help?</span>
      </button>
    </div>
  </div>
</template>
