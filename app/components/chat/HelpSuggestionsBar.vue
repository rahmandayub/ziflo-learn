<script setup lang="ts">
import { computed } from 'vue'
import type { HelpSuggestion } from '~/composables/useHelpSuggestions'
import { LEVEL_CONFIGS } from '~/composables/useHelpSuggestions'
import { t } from '~/utils/i18n'

const props = withDefaults(
  defineProps<{
    suggestions: HelpSuggestion[]
    stage: 1 | 2 | 3
    isVisible: boolean
    isRequesting: boolean
    userLevel: string
    tryWithoutHelp: boolean
    activeReadText: string | null
    activeReadTranslation?: string | null
    showIndonesian: boolean
    screenState?: string
    // Remaining explicit Hint presses (P3.14). 0 disables the affordance.
    hintsRemaining?: number
    hintsExhausted?: boolean
    // Render mode: 'pill' shows only the minimal pill (live view),
    // 'detail' shows only the full suggestions + say-this card (in sheet).
    mode?: 'pill' | 'detail'
  }>(),
  { screenState: '', hintsRemaining: 0, hintsExhausted: false, mode: 'pill' }
)

const emit = defineEmits<{
  (e: 'select-suggestion', suggestion: HelpSuggestion): void
  (e: 'advance-stage'): void
  (e: 'dismiss'): void
  (e: 'toggle-try-without-help'): void
  (e: 'toggle-indonesian'): void
  (e: 'play-audio', text: string): void
  (e: 'manual-trigger'): void
  // Minimal-pill tap: request + open the hint sheet (mobile) or zone (desktop).
  (e: 'open-sheet'): void
}>()

const levelKey = computed(() =>
  props.userLevel in LEVEL_CONFIGS ? (props.userLevel as keyof typeof LEVEL_CONFIGS) : 'Intermediate'
)
const hasAudio = computed(() => LEVEL_CONFIGS[levelKey.value].hasAudio)
const hasTranslation = computed(() => LEVEL_CONFIGS[levelKey.value].hasTranslation)

const stageLabel = computed(() => {
  if (props.stage === 1) return 'Hint'
  if (props.stage === 2) return 'Start with…'
  return 'Try saying…'
})

const formatSuggestionText = (text: string) => {
  if (props.stage === 1) {
    return text.replace(/^["'“](.*)["'”]$/, '$1').trim()
  }
  if (props.stage === 2) {
    return text.replace(/^["'“](.*)["'”]$/, '$1').trim()
  }
  const unquoted = text.replace(/^["'“](.*)["'”]$/, '$1').trim()
  return `"${unquoted}"`
}

// A hint that arrives on its own (timer, meta utterance) must be readable in
// the live view: the detail block is desktop-only and the sheet opens only on
// tap, so the live bar shows the first suggestion itself.
const primaryHintText = computed(() => {
  if (!props.isVisible) return ''
  const first = props.suggestions[0]
  return first ? formatSuggestionText(first.text) : ''
})
</script>

<template>
  <div class="w-full flex flex-col items-center pointer-events-auto px-4 select-none max-w-[700px] mx-auto">
    <!-- Active suggestion display to say to Kai -->
    <div
      v-if="activeReadText"
      class="mb-2 max-w-[680px] mx-auto w-full bg-emerald-50 border border-emerald-200 text-ink rounded-2xl px-4 py-2.5 shadow-xs flex items-center justify-between gap-3 animate-fade-in"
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

    <!-- Hint detail content: rendered inside the mobile sheet (or desktop
         popover zone). The sheet provides the chrome; this is just content. -->
    <div
      v-if="isVisible && suggestions.length > 0"
      class="hint-sheet w-full space-y-2.5"
      :class="mode === 'pill' ? 'hidden xl:block' : ''"
      role="region"
      aria-label="Suggested responses"
      aria-live="polite"
    >
      <!-- Suggestion chips (Clicking displays suggestion, does NOT auto-send) -->
      <div class="flex flex-wrap items-center gap-2 pt-0.5">
        <button
          v-for="(s, sIdx) in suggestions"
          :key="'sugg-' + sIdx"
          type="button"
          class="px-3 py-2 rounded-xl text-xs sm:text-[13px] font-medium bg-canvas hover:bg-coral-soft hover:text-coral hover:border-coral/40 border border-border text-ink transition-all shadow-2xs cursor-pointer flex flex-col items-start gap-0.5 text-left focus:outline-none focus:ring-2 focus:ring-coral/40"
          :title="'Select suggestion: ' + s.text"
          @click="emit('select-suggestion', s)"
        >
          <span class="leading-snug">{{ formatSuggestionText(s.text) }}</span>
          <span
            v-if="showIndonesian && s.translation_id"
            class="text-xs text-ink-muted font-normal block leading-tight italic"
          >
            {{ s.translation_id }}
          </span>
        </button>

        <!-- More help: secondary text button -->
        <button
          v-if="stage < 3"
          type="button"
          class="min-h-[44px] px-3 py-2 rounded-full text-xs font-semibold text-[#D9381E] hover:bg-coral-soft transition cursor-pointer flex items-center gap-1 focus:outline-none focus:ring-2 focus:ring-coral/40"
          title="Show more specific hints and sentence starters"
          aria-label="Show more specific hints"
          @click="emit('advance-stage')"
        >
          <span>More help →</span>
        </button>
      </div>

      <!-- Footer controls row: translate + more time, no second header -->
      <div class="flex items-center gap-2 pt-2 px-1 border-t border-border/40 text-xs">
        <button
          v-if="hasTranslation"
          type="button"
          class="min-h-[44px] px-3 py-2 rounded-full border text-xs font-semibold flex items-center justify-center gap-1 transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40 shrink-0"
          :class="showIndonesian ? 'bg-coral-soft border-coral/50 text-[#D9381E]' : 'border-border bg-white hover:bg-slate-50 text-ink'"
          :aria-pressed="showIndonesian ? 'true' : 'false'"
          title="Translate hint suggestions to Indonesian"
          :aria-label="showIndonesian ? 'Hide hint translation' : 'Translate hint suggestions to Indonesian'"
          @click="emit('toggle-indonesian')"
        >
          <svg class="w-3.5 h-3.5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <path d="m5 8 6 6"/>
            <path d="m4 14 6-6 2-3"/>
            <path d="M2 5h12"/>
            <path d="M7 2h1"/>
            <path d="m22 22-5-10-5 10"/>
            <path d="M14 18h6"/>
          </svg>
          <span class="font-bold">{{ showIndonesian ? '✓ ID' : 'ID' }}</span>
        </button>
        <button
          type="button"
          class="min-h-[44px] px-4 py-2 rounded-full text-xs font-semibold transition cursor-pointer flex items-center gap-1.5 focus:outline-none focus:ring-2 focus:ring-coral/40 border border-dashed"
          :class="tryWithoutHelp ? 'text-[#D9381E] border-coral/50 bg-coral-soft' : 'text-ink-muted border-border hover:text-ink hover:bg-black/5'"
          :aria-pressed="tryWithoutHelp ? 'true' : 'false'"
          title="Add 6 more seconds before hints appear"
          aria-label="Give me more time before hints appear"
          @click="emit('toggle-try-without-help')"
        >
          <svg class="w-4 h-4 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
            <circle cx="12" cy="12" r="10"></circle>
            <polyline points="12 6 12 12 16 14"></polyline>
          </svg>
          <span>{{ tryWithoutHelp ? '✓ Extra time added (+6s)' : 'Give me more time' }}</span>
        </button>
      </div>
    </div>

    <!-- Live hint without the sheet: an unasked hint would otherwise be
         invisible on mobile, where the detail block is hidden and the sheet
         stays closed. It takes the pill's place; tapping opens the sheet for
         the full list. With nothing to show, the pill asks for a hint and
         shows the remaining manual budget. -->
    <div
      v-if="!activeReadText"
      class="flex items-center justify-center min-h-[30px] w-full"
      :class="mode === 'detail' ? 'hidden' : 'xl:hidden'"
    >
      <button
        v-if="primaryHintText"
        type="button"
        data-hint-live
        class="group w-full max-w-[520px] min-h-[52px] text-left rounded-2xl border border-coral/25 bg-coral-soft/60 py-2 pl-2.5 pr-2 shadow-2xs flex items-center gap-2.5 animate-fade-in cursor-pointer transition-colors hover:border-coral/45 hover:bg-coral-soft active:bg-coral-soft focus:outline-none focus:ring-2 focus:ring-coral/40"
        :title="t('hint.showTitle')"
        @click="emit('open-sheet')"
      >
        <span
          class="w-8 h-8 shrink-0 rounded-full bg-surface ring-1 ring-coral/20 text-coral flex items-center justify-center"
          aria-hidden="true"
        >
          <svg
            class="w-4 h-4"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.9"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"></path>
            <path d="M9 18h6"></path>
            <path d="M10 22h4"></path>
          </svg>
        </span>
        <span class="min-w-0 flex-1">
          <span class="block text-[10px] font-bold uppercase tracking-[0.14em] leading-none mb-1 text-[#D9381E]">{{ stageLabel }}</span>
          <span class="block text-[13px] leading-snug text-ink line-clamp-2">{{ primaryHintText }}</span>
        </span>
        <svg
          class="w-4 h-4 shrink-0 text-ink-muted/70 group-hover:text-coral transition-colors"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <polyline points="9 18 15 12 9 6"></polyline>
        </svg>
      </button>

      <button
        v-else
        id="hintBtn"
        type="button"
        class="min-h-[44px] text-xs font-semibold px-3.5 py-1.5 rounded-full border transition shadow-2xs flex items-center gap-1.5 focus:outline-none focus:ring-2 focus:ring-coral/40"
        :class="
          hintsExhausted
            ? 'text-ink-muted/70 bg-surface-soft border-border/60 cursor-not-allowed'
            : 'text-ink bg-surface hover:bg-coral-soft hover:text-ink border-border cursor-pointer'
        "
        :disabled="hintsExhausted"
        :aria-disabled="hintsExhausted ? 'true' : 'false'"
        :title="hintsExhausted ? t('hint.exhaustedTitle') : t('hint.showTitle')"
        :aria-label="hintsExhausted ? t('hint.exhausted') : t('hint.show', { count: hintsRemaining })"
        @click="emit('manual-trigger'); emit('open-sheet')"
      >
        <span class="select-none" aria-hidden="true">💡</span>
        <span>{{ t('hint.label') }}</span>
        <span
          v-if="!hintsExhausted"
          class="text-[11px] font-bold tabular-nums text-ink-muted bg-canvas border border-border/70 rounded-full px-1.5 py-0.5 leading-none"
          aria-hidden="true"
        >{{ hintsRemaining }}</span>
      </button>
    </div>
  </div>
</template>
