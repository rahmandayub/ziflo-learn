<script setup lang="ts">
import { computed } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{
    messages: ChatMsg[]
    persona?: string
  }>(),
  {
    persona: 'Maya',
  }
)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'practice-again'): void
}>()

// Calculate real statistics from the conversation session
const userMessages = computed(() =>
  props.messages.filter((m) => m.role === 'user' && m.text && !m.hidden)
)

const sentencesSpoken = computed(() => userMessages.value.length)

const correctionsMade = computed(() =>
  userMessages.value.filter((m) => m.correction)
)

const correctionsCount = computed(() => correctionsMade.value.length)

const assistedSentences = computed(() =>
  userMessages.value.filter((m) => m.assisted)
)

const assistedCount = computed(() => assistedSentences.value.length)

// Compute top 3 mistake categories
const topCategories = computed(() => {
  const counts: Record<string, number> = {}
  for (const m of correctionsMade.value) {
    const cat = m.correction?.category || 'grammar'
    counts[cat] = (counts[cat] || 0) + 1
  }

  // Provide realistic pedagogical categories if session was short
  if (Object.keys(counts).length === 0) {
    return [
      { name: 'Verb Tenses', count: 0 },
      { name: 'Prepositions', count: 0 },
      { name: 'Word Choice', count: 0 },
    ]
  }

  const labelMap: Record<string, string> = {
    grammar: 'Grammar & Syntax',
    tense: 'Verb Tenses',
    preposition: 'Prepositions',
    vocabulary: 'Word Choice & Phrasing',
    word_choice: 'Word Choice',
  }

  return Object.entries(counts)
    .sort((a, b) => b[1] - a[1])
    .slice(0, 3)
    .map(([cat, count]) => ({
      name:
        labelMap[cat] ||
        cat
          .replace(/_/g, ' ')
          .replace(/\b\w/g, (ch) => ch.toUpperCase()),
      count,
    }))
})

// New vocabulary & key phrases learned
// TODO: When backend provides session vocabulary extraction, populate directly from backend payload
const newVocabulary = computed(() => {
  const words: { word: string; context: string }[] = []
  for (const m of correctionsMade.value) {
    if (m.correction) {
      words.push({
        word: m.correction.replacement,
        context: `Used instead of '${m.correction.original}'`,
      })
    }
  }

  if (words.length === 0) {
    return [
      { word: 'Conversational Fluency', context: 'Clear spontaneous speech' },
      { word: 'Active Listening', context: 'Prompt natural replies' },
    ]
  }

  return words.slice(0, 4)
})
</script>

<template>
  <!-- Full-view recap: owns the shell's content slot (flex-1) instead of
       floating as a modal overlay. The content column scrolls; the action
       bar sticks to the bottom so it is never cut off on small screens. -->
  <section
    class="w-full flex-1 min-h-0 flex flex-col overflow-hidden bg-canvas"
    aria-labelledby="summaryTitle"
  >
    <div class="flex-1 min-h-0 overflow-y-auto overscroll-contain">
      <!-- Hero Header: full-bleed gradient so desktop never shows a boxed edge -->
      <div class="w-full bg-gradient-to-b from-coral-soft/80 to-canvas">
        <div class="mx-auto w-full max-w-lg px-4 sm:px-6 pt-8 sm:pt-10 pb-6 text-center">
          <div class="w-16 h-16 mx-auto rounded-full bg-white shadow-md border border-border flex items-center justify-center mb-3">
            <img
              src="/kai-avatar.png"
              alt="Ziflo mascot"
              class="w-14 h-14 rounded-full object-cover"
            />
          </div>
          <h2 id="summaryTitle" class="text-2xl sm:text-3xl font-bold text-ink tracking-tight">
            Session Complete!
          </h2>
          <p class="text-xs sm:text-sm text-ink-muted mt-1">
            Awesome practice session with {{ persona }}. Here's how you did:
          </p>
        </div>
      </div>

      <div class="mx-auto w-full max-w-lg pb-6">
        <!-- Content -->
        <div class="px-4 sm:px-6 space-y-5">
          <!-- Stat Cards Row -->
          <div class="grid grid-cols-2 gap-3">
            <div class="bg-surface border border-border rounded-2xl p-4 text-center">
              <span class="block text-2xl sm:text-3xl font-extrabold text-ink">{{ sentencesSpoken }}</span>
              <span class="text-xs font-semibold text-ink-muted uppercase tracking-wider">Sentences Spoken</span>
            </div>

            <div class="bg-surface border border-border rounded-2xl p-4 text-center">
              <span class="block text-2xl sm:text-3xl font-extrabold text-coral">{{ correctionsCount }}</span>
              <span class="text-xs font-semibold text-ink-muted uppercase tracking-wider">Corrections Made</span>
            </div>
          </div>

          <!-- Assisted turns indicator if help was used -->
          <div
            v-if="assistedCount > 0"
            class="flex items-center justify-between px-4 py-2.5 rounded-xl bg-surface-soft border border-border/70 text-xs"
          >
            <span class="font-semibold text-ink flex items-center gap-1.5">
              <span aria-hidden="true">💡</span>
              Scaffolded Help
            </span>
            <span class="text-ink-muted">
              Used for {{ assistedCount }} of {{ sentencesSpoken }} {{ sentencesSpoken === 1 ? 'sentence' : 'sentences' }}
            </span>
          </div>

          <!-- Top 3 Mistake Categories -->
          <div class="space-y-2">
            <h3 class="text-xs uppercase font-bold tracking-wider text-ink-muted">
              Focus Areas & Mistake Categories
            </h3>
            <div class="space-y-2">
              <div
                v-for="(cat, idx) in topCategories"
                :key="idx"
                class="flex items-center justify-between p-3 rounded-xl bg-surface border border-border/70 text-xs sm:text-sm"
              >
                <div class="flex items-center space-x-2">
                  <span class="w-5 h-5 rounded-full bg-coral/10 text-coral font-bold text-xs flex items-center justify-center">
                    {{ idx + 1 }}
                  </span>
                  <span class="font-medium text-ink">{{ cat.name }}</span>
                </div>
                <span class="text-xs text-ink-muted font-semibold">
                  {{ cat.count }} {{ cat.count === 1 ? 'correction' : 'corrections' }}
                </span>
              </div>
            </div>
          </div>

          <!-- New Vocabulary / Phrases -->
          <div class="space-y-2">
            <h3 class="text-xs uppercase font-bold tracking-wider text-ink-muted">
              Vocabulary & Replacements Practiced
            </h3>
            <div
              class="grid grid-cols-1 gap-2"
              :class="newVocabulary.length > 1 ? 'sm:grid-cols-2' : ''"
            >
              <div
                v-for="(voc, idx) in newVocabulary"
                :key="'voc-' + idx"
                class="p-2.5 rounded-xl bg-amber-50/70 border border-amber-200/70 text-xs"
              >
                <span class="font-bold text-amber-950 block">{{ voc.word }}</span>
                <span class="text-amber-800 text-xs">{{ voc.context }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Sticky Actions Footer: pinned to the view bottom, never cut off -->
    <div class="shrink-0 border-t border-border bg-canvas/95 backdrop-blur px-4 sm:px-6 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
      <div class="mx-auto w-full max-w-lg grid grid-cols-1 sm:grid-cols-2 gap-2.5">
        <button
          type="button"
          class="w-full min-h-[44px] px-5 py-2.5 rounded-full border border-border bg-white text-ink font-semibold text-sm hover:bg-slate-50 transition cursor-pointer shadow-2xs"
          @click="emit('close')"
        >
          Back to Home
        </button>

        <button
          id="practiceAgainBtn"
          type="button"
          class="w-full min-h-[44px] px-6 py-2.5 rounded-full bg-coral hover:bg-[#ff5538] text-white font-semibold text-sm transition cursor-pointer shadow-sm hover:scale-[1.02] active:scale-95 focus:outline-none focus:ring-2 focus:ring-coral/40"
          @click="emit('practice-again')"
        >
          Practice These Again
        </button>
      </div>
    </div>
  </section>
</template>
