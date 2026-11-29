<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { useSavedCorrections } from '~/composables/useSavedCorrections'
import { splitFullCorrection, normalizeCategory, categoryLabel, type ErrorSpan } from '~/utils/analysisValidator'
import { categoryOccurrence, repeatMarker } from '~/utils/correctionStore'
import { enhancementDogfood } from '~/utils/enhancementDogfood'
import { t } from '~/utils/i18n'

const props = withDefaults(
  defineProps<{
    messages: ChatMsg[]
    screenState?: string
    highlightId?: number | null
    // Turn id hovered in the chat stream, so the matching card can answer.
    hoveredTurnId?: number | null
    forceVisible?: boolean
    // Inside the mobile sheet the sheet owns the header (Live Notes + X),
    // so the panel hides its own Hide-notes row to avoid a double header.
    hideHeader?: boolean
  }>(),
  { screenState: '', highlightId: null, hoveredTurnId: null, forceVisible: false, hideHeader: false }
)

const emit = defineEmits<{
  (e: 'open-saved'): void
  (e: 'hover-correction', id: number | null): void
}>()

const isCollapsed = ref(false)
const expandedExamples = ref<Record<number, boolean>>({})
const tipDismissed = ref(false)
// Enhancement cards the learner hid. The card stays hidden for the session;
// the choice is logged to the dogfood log, not persisted.
const enhancementHidden = ref<Record<number, boolean>>({})
const toastText = ref<string | null>(null)
let toastTimer: ReturnType<typeof setTimeout> | null = null

const { isSaved, toggle } = useSavedCorrections()

const sessionCorrections = computed(() =>
  props.messages.filter(
    (m) =>
      m.role === 'user' &&
      (m.correction ||
        (m.analysis && m.analysis.status === 'corrected') ||
        // A v2 turn can be grammatically correct and still deserve a card:
        // that is the whole point of the enhancement layer. While the second
        // frame is still in flight the turn shows a placeholder card, so it
        // must count here too or the placeholder would have no home.
        m.enhancementPending ||
        (m.enhancement && m.enhancement.alternatives.length > 0)) &&
      !m.hidden
  )
)

// The newest correction explains itself without a click; older ones collapse so
// a long session does not turn the panel into a wall of prose.
const newestCorrectionId = computed<number | null>(() => {
  const last = sessionCorrections.value[sessionCorrections.value.length - 1]
  return last ? last.id : null
})

// The newest correction always opens itself; older ones follow whatever the
// learner chose, defaulting to collapsed. "Newest" is checked first so a card
// that was open before the next correction arrived folds itself away.
const isWhyOpen = (msg: ChatMsg): boolean => {
  if (msg.id === newestCorrectionId.value) return expandedExamples.value[msg.id] !== false
  return expandedExamples.value[msg.id] === true
}

// Repeat marker: "this is the 3rd time you've hit Verb Form". Counted over the
// corrections that came before this one, in session order.
const repeatNote = (msg: ChatMsg): string | null => {
  const records = sessionCorrections.value
    .filter((m) => m.id <= msg.id)
    .map((m) => m.turnCorrection)
    .filter(Boolean) as { category: string }[]
  const category = msg.turnCorrection?.category || msg.analysis?.errors[0]?.category || msg.correction?.category
  if (!category || records.length < 2) return null
  const occurrence = categoryOccurrence(records as any, category)
  return repeatMarker(occurrence, formatCategory(category))
}

const showToast = (msg: string) => {
  if (toastTimer) clearTimeout(toastTimer)
  toastText.value = msg
  toastTimer = setTimeout(() => {
    toastText.value = null
    toastTimer = null
  }, 2200)
}

const toggleExamples = (msgId: number) => {
  // Toggle from what is actually rendered, not from the raw override map, or
  // the first click on the auto-opened newest card would appear to do nothing.
  const msg = props.messages.find((m) => m.id === msgId)
  const wasOpen = msg ? isWhyOpen(msg) : !!expandedExamples.value[msgId]
  expandedExamples.value[msgId] = !wasOpen
  // Dogfooding: opening Why on a turn that carries an enhancement counts as
  // engaging with the style card. First action per turn wins.
  if (!wasOpen && msg && msg.enhancement && msg.enhancement.alternatives.length > 0) {
    enhancementDogfood.interacted(msg.turnId ?? msg.id, 'expanded')
  }
}

// Hiding the style ("More natural") card. Logged to the dogfood log.
const hideEnhancement = (msg: ChatMsg) => {
  enhancementHidden.value[msg.id] = true
  enhancementDogfood.interacted(msg.turnId ?? msg.id, 'dismissed')
}

const enhancementVisible = (msg: ChatMsg): boolean =>
  !!msg.enhancement && msg.enhancement.alternatives.length > 0 && !enhancementHidden.value[msg.id]

const isMsgSaved = (m: ChatMsg): boolean => {
  if (m.analysis && m.analysis.errors.length > 0) {
    return isSaved(m.analysis.original, m.analysis.corrected_full)
  }
  if (!m.correction) return false
  return isSaved(m.correction.original, m.correction.replacement)
}

const isSTTError = (m: ChatMsg): boolean => {
  const err: any = (m.analysis?.errors[0] as any) || {}
  return err.likely_stt_error === true || (m as any).likely_stt_error === true
}

const toggleSave = (m: ChatMsg) => {
  // Tahap-2: STT-misheard items are never saved by default.
  if (isSTTError(m)) {
    showToast('Not saved — maybe misheard')
    return
  }
  const orig = m.analysis?.original || m.correction?.original || m.text
  const corr = m.analysis?.corrected_full || m.correction?.replacement || ''
  const err: any = m.analysis?.errors[0] as any
  const whyWrong: string | undefined = err?.why_wrong
  const rule = m.analysis?.errors[0]?.rule || m.feedback || ''
  const ruleId = m.analysis?.errors[0]?.rule_id_hint
  const category = m.analysis?.errors[0]?.category || (m.correction as any)?.category
  const wasSaved = isMsgSaved(m)

  toggle({
    original: orig,
    corrected: corr,
    explanation: whyWrong || rule,
    ...(ruleId ? { explanationId: ruleId } : {}),
    ...(category ? { category } : {}),
    ...(whyWrong && rule && whyWrong !== rule ? { whyWrong, rule } : {}),
    // A saved item stays anchored to the turn it came from.
    ...(m.turnId !== undefined ? { turnId: m.turnId } : {}),
  } as any)

  showToast(wasSaved ? 'Removed from saved' : 'Saved to practice list')
}

const scrollToMessage = (messageId: number) => {
  if (typeof document === 'undefined') return
  const el = document.getElementById(`msg-${messageId}`)
  if (!el) {
    showToast('Message scrolled out of view')
    return
  }

  const prefersReduced =
    typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  el.scrollIntoView({ behavior: prefersReduced ? 'auto' : 'smooth', block: 'center' })
  el.focus({ preventScroll: true })
  el.classList.add('ring-4', 'ring-coral/50', 'ring-offset-2')
  setTimeout(() => {
    el.classList.remove('ring-4', 'ring-coral/50', 'ring-offset-2')
  }, 1500)
}

const formatCategory = (cat?: string): string => {
  if (!cat) return 'GRAMMAR'
  const norm = normalizeCategory(cat)
  const label = categoryLabel(norm)
  return label.toUpperCase()
}

const getPanelSegments = (msg: ChatMsg) => {
  if (msg.analysis && msg.analysis.errors.length > 0) {
    return splitFullCorrection(msg.text, msg.analysis.corrected_full, msg.analysis.errors).correctedSegments
  }
  const orig = msg.correction?.original || ''
  const repl = msg.correction?.replacement || ''
  const dummyErrors: ErrorSpan[] = orig && repl ? [{
    span_original: orig,
    span_corrected: repl,
    category: (msg.correction?.category || 'other') as any,
    rule: msg.feedback || '',
    example_correct: repl,
    example_incorrect: orig,
  }] : []
  const correctedFull = repl && msg.text.includes(orig) ? msg.text.replace(orig, repl) : (repl || msg.text)
  return splitFullCorrection(msg.text, correctedFull, dummyErrors).correctedSegments
}

const getOriginalSegments = (msg: ChatMsg) => {
  if (msg.analysis && msg.analysis.errors.length > 0) {
    return splitFullCorrection(msg.text, msg.analysis.corrected_full, msg.analysis.errors).originalSegments
  }
  const orig = msg.correction?.original || ''
  const repl = msg.correction?.replacement || ''
  const dummyErrors: ErrorSpan[] = orig && repl ? [{
    span_original: orig,
    span_corrected: repl,
    category: (msg.correction?.category || 'other') as any,
    rule: msg.feedback || '',
    example_correct: repl,
    example_incorrect: orig,
  }] : []
  const correctedFull = repl && msg.text.includes(orig) ? msg.text.replace(orig, repl) : (repl || msg.text)
  return splitFullCorrection(msg.text, correctedFull, dummyErrors).originalSegments
}

// Related tip for Why? expansion: matched by error category so tip lives with its correction.
const tipForCategory = (cat?: string): string | null => {
  const norm = normalizeCategory(cat).toLowerCase()
  if (norm === 'preposition') return "Pair prepositions naturally: 'on' for days (on Monday), 'at' for points (at school), 'in' for areas (in town)."
  if (norm === 'verb_form' || norm === 'tense' || norm === 'agreement') return 'For yesterday or finished actions, shift action words to past forms (went, bought, was).'
  if (norm === 'missing_word' || norm === 'missing_verb') return "Every sentence needs a verb. For identity, use 'I am a…' or 'I feel…'."
  if (norm === 'article') return "Use 'a'/'an' before singular countable nouns (a night owl, an early bird)."
  if (norm === 'word_choice' || norm === 'vocabulary') return 'Prefer natural collocations: make a mistake (not do a mistake).'
  if (norm === 'contraction') return "Contractions join words: I'm = I am. Use the apostrophe, don't drop it."
  if (norm === 'plural') return 'He/she/it takes -s in present (she likes, he goes); plurals add -s (cats).'
  if (norm === 'polite_phrase') return "Soften requests: 'I'd like…' or 'Could I have…' instead of a bare noun."
  if (norm === 'word_form') return "'indoors' is an adverb (stay indoors); 'indoor' is an adjective before a noun (indoor activities)."
  if (norm === 'word_order') return 'Keep natural order: subject + verb + object (I like cats).'
  if (norm === 'spelling') return 'Check spelling sound-alikes in context (goat, not god).'
  // Legacy fallbacks
  if (norm.includes('verb') || norm.includes('missing')) return "Every sentence needs a verb. For identity, use 'I am a…' or 'I feel…'."
  return null
}

const getWhyWrong = (msg: ChatMsg): string | null => {
  const err: any = msg.analysis?.errors[0] as any
  const w = err?.why_wrong
  if (typeof w === 'string' && w.trim()) return w.trim()
  return null
}

// A second, different correct example for a category the learner keeps
// hitting (P3.15). Reuses the model's own example when it differs from the
// sentence on screen; otherwise falls back to the category tip's pattern.
const getExtraExample = (msg: ChatMsg): string | null => {
  if (!repeatNote(msg)) return null
  const err: any = msg.analysis?.errors[0] as any
  const candidate = typeof err?.example_correct === 'string' ? err.example_correct.trim() : ''
  const alreadyShown = getExamples(msg).correct.trim()
  if (candidate && candidate.toLowerCase() !== alreadyShown.toLowerCase()) return candidate
  return null
}

const getRule = (msg: ChatMsg): string => {
  return msg.analysis?.errors[0]?.rule || msg.feedback || 'Rephrased for standard English grammar.'
}

const getExamples = (msg: ChatMsg): { correct: string; incorrect: string } => {
  if (msg.analysis && msg.analysis.errors.length > 0) {
    const err = msg.analysis.errors[0]
    if (!err) {
      return {
        correct: msg.analysis.corrected_full || msg.text,
        incorrect: msg.text,
      }
    }
    return {
      correct: err.example_correct || msg.analysis.corrected_full,
      incorrect: err.example_incorrect || msg.text,
    }
  }
  return {
    correct: msg.correction?.replacement || msg.text,
    incorrect: msg.correction?.original || msg.text,
  }
}

// Contextual Speaking Tip based on recent error categories or learner state
const contextualTip = computed(() => {
  // Check if learner recently expressed stuckness
  const lastUserMsg = [...props.messages].reverse().find((m) => m.role === 'user')
  if (lastUserMsg && lastUserMsg.feedbackStatus === 'not_applicable') {
    return {
      title: 'Speaking Tip: Feeling Stuck?',
      text: "Start your reply with 'I think...' or 'I usually...' to get your thoughts flowing naturally.",
    }
  }

  // Count error categories in this session
  const categoryCounts: Record<string, number> = {}
  for (const m of sessionCorrections.value) {
    const cat = m.analysis?.errors[0]?.category || m.correction?.category || 'other'
    categoryCounts[cat] = (categoryCounts[cat] || 0) + 1
  }

  if (categoryCounts['missing_word'] || categoryCounts['missing_verb']) {
    return {
      title: 'Speaking Tip: Complete Verbs',
      text: "Every English sentence needs a verb. When describing yourself or identity, remember 'I am a...' or 'I feel...'.",
    }
  }
  if (categoryCounts['verb_form'] || categoryCounts['tense'] || categoryCounts['agreement']) {
    return {
      title: 'Speaking Tip: Past Tense',
      text: "When talking about yesterday or finished actions, shift your action words to past forms (went, bought, was).",
    }
  }
  if (categoryCounts['preposition']) {
    return {
      title: 'Speaking Tip: Prepositions',
      text: "Pair prepositions naturally: use 'on' for days (on Monday), 'at' for specific points (at school), 'in' for areas (in town).",
    }
  }
  if (categoryCounts['article']) {
    return {
      title: 'Speaking Tip: Articles',
      text: "Use 'a' or 'an' before singular countable nouns (e.g., 'a night owl', 'an early bird').",
    }
  }

  return {
    title: 'Speaking Tip: Keep It Conversational',
    text: 'Keep your answers to 1-2 complete sentences. Kai will naturally bounce questions back to you!',
  }
})

const dismissTip = () => {
  tipDismissed.value = true
}

// --- Enhancement layer (v2) ------------------------------------------------
// Shown on its own, below the correction, because it answers a different
// question: not "is it wrong?" but "would a native speaker say it this way?".
// A turn can have neither, either, or both.
const enhancementFor = (msg: ChatMsg) => msg.enhancement

const hasEnhancement = (msg: ChatMsg): boolean =>
  !!msg.enhancement && msg.enhancement.alternatives.length > 0

// Human label for the register chip. "Blunt" is what the model reports when a
// learner uses a bare command in a setting that calls for a softer form.
const REGISTER_LABELS: Record<string, string> = {
  casual: 'Casual',
  neutral: 'Neutral',
  polite: 'Polite',
  formal: 'Formal',
}
const registerLabel = (r?: string): string =>
  (r && REGISTER_LABELS[r.toLowerCase()]) || (r ? r.charAt(0).toUpperCase() + r.slice(1) : '')

// A one-line summary of WHY these alternatives exist, phrased for the learner
// rather than as a schema dump.
const registerSummary = (msg: ChatMsg): string | null => {
  const e = msg.enhancement
  if (!e || e.registerMatch !== false) return null
  if (!e.expectedRegister) return 'This wording may not fit the situation.'
  return `This sounds ${registerLabel(e.detectedRegister).toLowerCase() || 'direct'} — here it calls for ${registerLabel(e.expectedRegister).toLowerCase()}.`
}

// Turns with a correction get a category pill; enhancement-only turns get an
// "Improve" pill so the panel never shows an empty category header.
const isEnhancementOnly = (msg: ChatMsg): boolean =>
  !(msg.correction || (msg.analysis && msg.analysis.status === 'corrected')) && hasEnhancement(msg)

</script>

<template>
  <!-- Desktop: parent controls xl visibility; mobile bottom-sheet uses force-visible -->
  <aside
    class="flex flex-col border-l border-border/80 bg-canvas transition-all duration-300 shrink-0 overflow-hidden select-none relative"
    :class="[
      isCollapsed && !forceVisible ? 'w-14' : 'w-80 2xl:w-[340px]',
      forceVisible ? '!w-full !border-l-0 !h-auto' : 'h-full',
    ]"
    aria-label="Practice notes and corrections side panel"
  >
    <!-- Live Toast Banner inside side panel -->
    <div
      v-if="toastText"
      class="absolute top-14 left-3 right-3 z-30 bg-ink text-white text-xs py-1.5 px-3 rounded-lg shadow-md flex items-center justify-between animate-fade-in"
      role="status"
      aria-live="polite"
    >
      <span>{{ toastText }}</span>
    </div>

    <!-- Header with Clear Collapse Toggle (WCAG AA accessible).
         Hidden inside the mobile sheet: the sheet owns its own header. -->
    <div v-if="!hideHeader" class="p-3.5 border-b border-border/70 flex items-center justify-between bg-canvas shrink-0">
      <div v-if="!isCollapsed" class="flex items-center space-x-2 min-w-0">
        <span class="text-base select-none" aria-hidden="true">📝</span>
        <h2 class="text-xs font-bold uppercase tracking-wider text-ink">Live Notes</h2>
      </div>

      <button
        type="button"
        class="p-1.5 rounded-lg text-ink-muted hover:text-ink hover:bg-black/5 transition cursor-pointer flex items-center gap-1 focus:outline-none focus:ring-2 focus:ring-coral/40"
        :class="isCollapsed ? 'mx-auto' : ''"
        :title="isCollapsed ? 'Show live notes' : 'Hide notes'"
        :aria-label="isCollapsed ? 'Show live notes' : 'Hide notes'"
        :aria-expanded="!isCollapsed"
        @click="isCollapsed = !isCollapsed"
      >
        <span v-if="!isCollapsed" class="text-xs font-semibold text-ink-muted hover:text-ink">Hide notes</span>
        <svg
          class="w-4 h-4 stroke-[2] transition-transform duration-200"
          :class="isCollapsed ? 'rotate-180' : ''"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
        >
          <path d="m9 18 6-6-6-6" stroke-linecap="round" stroke-linejoin="round"/>
        </svg>
      </button>
    </div>

    <!-- Collapsed View Indicator -->
    <div v-if="isCollapsed" class="flex-1 flex flex-col items-center py-6 space-y-4">
      <button
        type="button"
        class="relative p-2 rounded-xl text-ink-muted hover:text-ink hover:bg-black/5 transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
        title="Show live notes"
        aria-label="Show live notes"
        @click="isCollapsed = false"
      >
        <span class="text-lg select-none" aria-hidden="true">💡</span>
        <span
          v-if="sessionCorrections.length > 0"
          class="absolute -top-1 -right-1 min-w-4 h-4 px-1 rounded-full bg-coral text-white text-xs font-bold flex items-center justify-center shadow-xs"
          :aria-label="sessionCorrections.length + ' corrections'"
        >
          {{ sessionCorrections.length }}
        </span>
      </button>

      <button
        type="button"
        class="p-2 rounded-xl text-ink-muted hover:text-coral hover:bg-coral-soft transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
        title="Open Saved Corrections"
        aria-label="Open Saved Corrections"
        @click="emit('open-saved')"
      >
        <svg class="w-5 h-5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
          <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
        </svg>
      </button>
    </div>

    <!-- Expanded View Content: dimmed while recording to reduce reading load -->
    <div v-else class="flex-1 overflow-y-auto p-4 space-y-5" :class="screenState === 'recording' ? 'opacity-60 pointer-events-none' : ''">
      <!-- Live Corrections Section.
           Inside the mobile sheet the sheet header owns the count, so this
           row shows only on desktop (force-visible without hideHeader). -->
      <div class="space-y-3">
        <div v-if="!hideHeader" class="flex items-center justify-between">
          <h3 class="text-xs font-bold uppercase tracking-wider text-ink-muted">
            Corrections ({{ sessionCorrections.length }})
          </h3>

          <button
            type="button"
            class="text-xs font-semibold text-coral hover:text-[#D9381E] hover:underline cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40 rounded px-1"
            @click="emit('open-saved')"
          >
            Saved list →
          </button>
        </div>

        <div v-if="sessionCorrections.length === 0" class="p-4 rounded-xl bg-surface border border-border/70 text-center shadow-2xs">
          <p class="text-sm text-ink-muted">{{ t('notes.noErrors') }}</p>
        </div>

        <div v-else class="space-y-2.5">
          <div
            v-for="msg in sessionCorrections"
            :key="'panel-' + msg.id"
            :id="'panel-' + msg.id"
            tabindex="-1"
            class="p-3.5 rounded-xl bg-surface border text-sm space-y-2 shadow-2xs transition-all hover:border-border/90 focus:outline-none focus:ring-2 focus:ring-coral/40"
            :class="[
              highlightId === msg.id ? 'border-coral ring-4 ring-coral/40' : 'border-border',
              hoveredTurnId !== null && hoveredTurnId === msg.id ? 'border-coral/70 ring-2 ring-coral/25' : '',
            ]"
            @mouseenter="emit('hover-correction', msg.id)"
            @mouseleave="emit('hover-correction', null)"
          >
            <!-- Header row: Category pill + Bookmark button -->
            <div class="flex items-center justify-between gap-2">
              <button
                type="button"
                class="px-2 py-0.5 rounded-full text-xs font-bold tracking-wider bg-surface-soft text-ink border border-border hover:bg-border/40 transition cursor-pointer text-left focus:outline-none focus:ring-2 focus:ring-coral/40"
                :title="isEnhancementOnly(msg) ? 'Click to view in chat: wording' : 'Click to view in chat: ' + formatCategory(msg.analysis?.errors[0]?.category || msg.correction?.category)"
                :aria-label="isEnhancementOnly(msg) ? 'View wording note in chat' : 'View correction in chat: ' + formatCategory(msg.analysis?.errors[0]?.category || msg.correction?.category)"
                @click="scrollToMessage(msg.id)"
              >
                {{ isEnhancementOnly(msg) ? 'Wording' : formatCategory(msg.analysis?.errors[0]?.category || msg.correction?.category) }}
              </button>

              <div class="flex items-center gap-1">
                <!-- Jump to bubble link button -->
                <button
                  type="button"
                  class="p-1 rounded text-ink-muted hover:text-ink hover:bg-black/5 transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
                  title="Scroll to bubble in chat"
                  aria-label="Scroll to bubble in chat"
                  @click="scrollToMessage(msg.id)"
                >
                  <svg class="w-3.5 h-3.5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                    <path d="M15 3h6v6M10 14L21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" stroke-linecap="round" stroke-linejoin="round"/>
                  </svg>
                </button>

                <!-- Maybe misheard note (STT): no save action -->
                <span
                  v-if="isSTTError(msg)"
                  class="text-xs font-medium text-ink-muted italic px-1"
                  title="Maybe misheard"
                >
                  {{ t('notes.maybeMisheard') }}
                </span>
                <!-- Bookmark Save/Saved Toggle button (hidden for STT items) -->
                <button
                  v-else
                  type="button"
                  class="p-1 rounded transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40"
                  :class="isMsgSaved(msg) ? 'text-coral' : 'text-ink-muted hover:text-coral hover:bg-coral-soft/50'"
                  :title="isMsgSaved(msg) ? t('notes.saved') : t('notes.save')"
                  :aria-label="isMsgSaved(msg) ? t('notes.saved') : t('notes.save')"
                  :aria-pressed="isMsgSaved(msg) ? 'true' : 'false'"
                  @click="toggleSave(msg)"
                >
                  <svg
                    class="w-4 h-4"
                    :class="isMsgSaved(msg) ? 'fill-coral text-coral' : 'stroke-[2] fill-none'"
                    viewBox="0 0 24 24"
                    stroke="currentColor"
                  >
                    <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
                  </svg>
                </button>
              </div>
            </div>

            <!-- Full explanation lives here: what was said (wrong words
                 struck), what it should be, and the rule. The chat bubble only
                 marks the sentence and links here, so nothing is printed twice.
                 An enhancement-only turn has no "wrong" version, so the
                 You-said/Better pair is replaced by the learner's sentence
                 followed by the register alternatives. -->
            <template v-if="!isEnhancementOnly(msg)">
            <div class="leading-relaxed">
              <span class="text-xs font-semibold uppercase tracking-wide text-ink-muted">{{ t('notes.youSaid') }}</span>
              <div class="mt-0.5 text-sm text-ink">
                <template v-for="(part, pIdx) in getOriginalSegments(msg)" :key="'porig-' + pIdx">
                  <span v-if="!part.isError">{{ part.text }}</span>
                  <span v-else class="line-through decoration-rose-500 decoration-2 font-semibold text-rose-900">{{ part.text }}</span>
                </template>
              </div>
            </div>
            <div class="leading-relaxed">
              <span class="text-xs font-semibold uppercase tracking-wide text-ink-muted">{{ t('notes.better') }}</span>
              <div
                class="mt-0.5 text-sm text-ink cursor-pointer select-text"
                @click="scrollToMessage(msg.id)"
              >
                <template v-for="(part, pIdx) in getPanelSegments(msg)" :key="'pcorr-' + pIdx">
                  <span v-if="!part.isChanged">{{ part.text }}</span>
                  <span v-else class="font-bold text-emerald-900 bg-emerald-50 px-0.5 rounded">{{ part.text }}</span>
                </template>
              </div>
            </div>

            <!-- One-line general rule -->
            <p class="text-sm text-ink leading-relaxed font-normal">
              {{ getRule(msg) }}
            </p>
            </template>

            <!-- Enhancement layer (v2), placeholder state: the correction is
                 already readable above, and the second frame is still in
                 flight. A light skeleton, not a spinner: the learner is not
                 blocked on this, and it must not look like an error. -->
            <div
              v-if="msg.enhancementPending && !hasEnhancement(msg)"
              class="space-y-2 pt-2 border-t border-border/40"
              aria-hidden="true"
            >
              <span class="text-xs font-semibold uppercase tracking-wide text-ink-faint">More natural</span>
              <div class="space-y-1.5 animate-pulse">
                <div class="h-3 w-3/4 rounded bg-border/50"></div>
                <div class="h-3 w-1/2 rounded bg-border/40"></div>
              </div>
            </div>

            <!-- Enhancement layer (v2): a better way to say the same thing,
                 grouped by register. Hidden entirely when the model found
                 nothing worth changing, or when the learner hid the card. -->
            <div
              v-if="enhancementVisible(msg)"
              class="space-y-2 pt-2 border-t border-border/40"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-semibold uppercase tracking-wide text-ink-muted">More natural</span>
                <span class="flex items-center gap-2">
                  <span
                    v-if="enhancementFor(msg)?.naturalnessScore !== undefined"
                    class="text-xs font-semibold text-ink-muted"
                    :title="enhancementFor(msg)?.naturalnessIssue || 'How natural this sounds to a native speaker'"
                  >
                    {{ enhancementFor(msg)?.naturalnessScore }}/5 natural
                  </span>
                  <button
                    type="button"
                    class="text-xs font-semibold text-ink-faint hover:text-ink hover:underline cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40 rounded px-1"
                    :aria-label="'Hide style suggestions for this turn'"
                    @click="hideEnhancement(msg)"
                  >
                    Hide
                  </button>
                </span>
              </div>

              <p v-if="registerSummary(msg)" class="text-xs text-ink-muted italic">
                {{ registerSummary(msg) }}
              </p>

              <ul class="space-y-2">
                <li
                  v-for="(alt, aIdx) in enhancementFor(msg)?.alternatives || []"
                  :key="'alt-' + msg.id + '-' + aIdx"
                  class="rounded-lg border border-border/70 bg-surface-soft/60 px-2.5 py-2 space-y-1"
                >
                  <div class="flex items-start gap-2">
                    <span class="shrink-0 mt-0.5 px-1.5 py-0.5 rounded text-xs font-bold uppercase tracking-wider bg-white text-ink-muted border border-border">
                      {{ registerLabel(alt.register) }}
                    </span>
                    <span class="text-sm text-ink leading-relaxed select-text">{{ alt.text }}</span>
                  </div>
                  <p v-if="alt.translation_id" class="text-xs text-ink-muted leading-relaxed pl-1">
                    {{ alt.translation_id }}
                  </p>
                  <p v-if="alt.when_to_use" class="text-xs text-ink-muted leading-relaxed pl-1">
                    <span class="font-semibold">When:</span> {{ alt.when_to_use }}
                  </p>
                  <p v-if="alt.why_better" class="text-xs text-ink-muted leading-relaxed pl-1">
                    <span class="font-semibold">Why:</span> {{ alt.why_better }}
                  </p>
                </li>
              </ul>

              <p v-if="enhancementFor(msg)?.praise" class="text-xs text-emerald-800 leading-relaxed">
                👍 {{ enhancementFor(msg)?.praise }}
              </p>
              <p
                v-if="enhancementFor(msg)?.priorityItem"
                class="text-xs font-semibold text-[#B3301A] bg-coral-soft border border-coral/30 rounded-lg px-2 py-1 leading-relaxed"
              >
                Focus: {{ enhancementFor(msg)?.priorityItem }}
              </p>
            </div>

            <!-- Repeat marker: the same category keeps coming back -->
            <p
              v-if="repeatNote(msg)"
              class="text-xs font-semibold text-[#B3301A] bg-coral-soft border border-coral/30 rounded-lg px-2 py-1 leading-relaxed"
            >
              {{ repeatNote(msg) }}
            </p>

            <!-- Why? text/secondary with chevron -->
            <div class="pt-1 flex items-center justify-between border-t border-border/40">
              <button
                type="button"
                class="text-xs font-semibold text-[#D9381E] hover:underline cursor-pointer focus:outline-none focus:ring-2 focus:ring-coral/40 rounded flex items-center gap-1 px-1 py-1"
                :aria-expanded="isWhyOpen(msg) ? 'true' : 'false'"
                :aria-controls="'why-' + msg.id"
                @click="toggleExamples(msg.id)"
              >
                <span>{{ t('notes.why') }}</span>
                <svg
                  class="w-3 h-3 transition-transform duration-150"
                  :class="isWhyOpen(msg) ? 'rotate-180' : ''"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="2.5"
                >
                  <path d="m6 9 6 6 6-6" stroke-linecap="round" stroke-linejoin="round"/>
                </svg>
              </button>
            </div>

            <!-- Expanded Why?: why_wrong + rule + examples + related speaking tip inside -->
            <div
              v-if="isWhyOpen(msg)"
              :id="'why-' + msg.id"
              class="pt-2 space-y-1.5 text-sm animate-fade-in"
            >
              <p v-if="getWhyWrong(msg)" class="text-sm text-ink leading-relaxed">
                {{ getWhyWrong(msg) }}
              </p>
              <p class="text-sm text-ink-muted leading-relaxed">
                <span class="font-semibold">{{ t('notes.rule') }}</span> {{ getRule(msg) }}
              </p>
              <div class="p-2 rounded-lg bg-emerald-50/80 border border-emerald-200/70 text-emerald-950 flex items-start gap-1.5">
                <span class="font-bold text-emerald-700 shrink-0">✓</span>
                <span class="font-medium leading-relaxed">{{ getExamples(msg).correct }}</span>
              </div>
              <div class="p-2 rounded-lg bg-rose-50/80 border border-rose-200/70 text-rose-950 flex items-start gap-1.5">
                <span class="font-bold text-rose-700 shrink-0">✗</span>
                <span class="font-medium leading-relaxed">{{ getExamples(msg).incorrect }}</span>
              </div>
              <!-- Repeated category: one more correct example so the pattern,
                   not just this sentence, is what gets learned. -->
              <div
                v-if="getExtraExample(msg)"
                class="p-2 rounded-lg bg-emerald-50 border border-emerald-300 text-emerald-950 flex items-start gap-1.5"
              >
                <span class="font-bold text-emerald-700 shrink-0">✓</span>
                <span class="font-medium leading-relaxed">
                  <span class="block text-xs font-bold uppercase tracking-wide text-emerald-800">{{ t('notes.anotherExample') }}</span>
                  {{ getExtraExample(msg) }}
                </span>
              </div>
              <div
                v-if="tipForCategory(msg.analysis?.errors[0]?.category || msg.correction?.category)"
                class="p-2 rounded-lg bg-amber-50 border border-amber-200/80 text-amber-950 flex items-start gap-1.5 text-xs"
              >
                <span aria-hidden="true">💡</span>
                <span class="leading-relaxed"><strong>{{ t('notes.speakingTip') }}</strong> {{ tipForCategory(msg.analysis?.errors[0]?.category || msg.correction?.category) }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Standalone tip only when no correction relates: dismissible, non-persistent -->
      <div
        v-if="!tipDismissed && sessionCorrections.length === 0"
        class="p-3.5 rounded-2xl bg-amber-50/90 border border-amber-200/80 space-y-1.5 text-xs shadow-2xs relative"
      >
        <div class="flex items-center justify-between">
          <span class="font-bold text-amber-950 text-xs flex items-center gap-1.5">
            <span aria-hidden="true">💡</span>
            {{ contextualTip.title }}
          </span>
          <button
            type="button"
            class="p-1 rounded text-amber-800 hover:text-amber-950 hover:bg-amber-100/60 transition cursor-pointer focus:outline-none focus:ring-2 focus:ring-amber-400"
            title="Dismiss tip"
            aria-label="Dismiss tip"
            @click="dismissTip"
          >
            <svg class="w-3.5 h-3.5 stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
              <line x1="18" y1="6" x2="6" y2="18"></line>
              <line x1="6" y1="6" x2="18" y2="18"></line>
            </svg>
          </button>
        </div>
        <p class="text-amber-900 leading-relaxed text-xs font-normal">
          {{ contextualTip.text }}
        </p>
      </div>
    </div>
  </aside>
</template>
