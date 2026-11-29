<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { splitFullCorrection, categoryLabel } from '~/utils/analysisValidator'
import { formatChatText } from '~/utils/chatFormat'
import { correctionCountLabel } from '~/utils/correctionStore'
import { t } from '~/utils/i18n'

const props = withDefaults(
  defineProps<{
    messages: ChatMsg[]
    persona?: string
    status?: string
    screenState?: string
    hintOpen?: boolean
    // Turn id currently highlighted from the notes panel (cross-highlight).
    highlightId?: number | null
  }>(),
  { persona: 'Kai', status: 'idle', screenState: '', hintOpen: false, highlightId: null }
)

const emit = defineEmits<{
  (e: 'seek-correction', id: number): void
  (e: 'hover-correction', id: number | null): void
}>()

const scrollEl = ref<HTMLElement | null>(null)
const showJump = ref(false)
let pinned = true

const isRecording = computed(() => props.screenState === 'recording')
// Peek stays visible while recording is off, even when the hint panel is open:
// the bubble is the quick-look, the sheet is the deep-dive.
const shouldShowFeedback = computed(() => !isRecording.value)

// Mobile peek: one bubble open at a time, collapsed by default. The corrected
// sentence is shown inline; the rule stays in Live Notes.
const expandedPeekId = ref<number | null>(null)
const isPeekOpen = (msg: ChatMsg): boolean => expandedPeekId.value === msg.id
const togglePeek = (id: number): void => {
  expandedPeekId.value = expandedPeekId.value === id ? null : id
}

const formatCategoryChip = (msg: ChatMsg): string => {
  const raw = msg.turnCorrection?.category || msg.analysis?.errors[0]?.category || msg.correction?.category || 'grammar'
  // categoryLabel maps to Title Case; keep word-boundary capitalization as
  // defense so custom/legacy categories still render as separate words.
  return categoryLabel(raw).replace(/\b\w/g, (c) => c.toUpperCase())
}

/**
 * Chat is a light indicator, not a second explanation.
 *
 * The bubble shows the learner's sentence with the wrong words marked, plus a
 * count chip. The corrected sentence and the rule belong to Live Notes, so the
 * same content is never printed twice on one screen.
 */
const getCorrectionSegments = (msg: ChatMsg) => {
  const analysis = msg.analysis && msg.analysis.errors.length > 0 ? msg.analysis : null
  const errors = analysis
    ? analysis.errors
    : msg.correction?.original && msg.correction?.replacement
      ? [{
          span_original: msg.correction.original,
          span_corrected: msg.correction.replacement,
          category: (msg.correction.category || 'other') as any,
          rule: msg.feedback || '',
          example_correct: msg.correction.replacement,
          example_incorrect: msg.correction.original,
        }]
      : []
  const correctedFull = analysis?.corrected_full || msg.correction?.replacement || msg.text
  return splitFullCorrection(msg.text, correctedFull, errors)
}

const correctionCount = (msg: ChatMsg): number => {
  const n = msg.turnCorrection?.errorSpans.length ?? msg.analysis?.errors.length ?? (msg.correction ? 1 : 0)
  return n
}

const isHighlighted = (msg: ChatMsg): boolean =>
  props.highlightId !== null && props.highlightId !== undefined && props.highlightId === msg.id

// Kai's answer is model output, so it can carry light Markdown and real line
// breaks. Parse it into lines/runs instead of printing the markers literally.
const getChatLines = (text: string) => formatChatText(text)

const PIN_THRESHOLD_PX = 80

const isPinned = (el: HTMLElement) =>
  el.scrollHeight - el.scrollTop - el.clientHeight <= PIN_THRESHOLD_PX

const scrollToBottom = () => {
  const el = scrollEl.value
  if (el) el.scrollTop = el.scrollHeight
}

const onScroll = () => {
  const el = scrollEl.value
  if (!el) return
  pinned = isPinned(el)
  showJump.value = !pinned
}

const jumpToLatest = () => {
  scrollToBottom()
  pinned = true
  showJump.value = false
}

watch(
  () => props.messages,
  (next, prev) => {
    // A new corrected turn closes the old peek so two inline corrections are
    // never open at once.
    if (expandedPeekId.value !== null) {
      const prevIds = new Set((prev || []).map((m) => m.id))
      const arrived = (next || []).some(
        (m) =>
          !prevIds.has(m.id) &&
          (m.correction || (m.analysis && m.analysis.status === 'corrected'))
      )
      if (arrived) expandedPeekId.value = null
    }
    nextTick(() => {
      if (pinned) {
        scrollToBottom()
        showJump.value = false
      } else {
        showJump.value = true
      }
    })
  },
  { deep: true }
)

onMounted(() => {
  nextTick(() => {
    scrollToBottom()
    onScroll()
  })
})
</script>

<template>
  <div class="relative flex-1 flex flex-col min-h-0 w-full overflow-hidden">
    <div aria-live="polite" aria-atomic="true" class="sr-only">
      <template v-if="messages.length > 0">
        {{ messages[messages.length - 1]?.role === 'kai' ? 'Kai: ' : 'You: ' }}{{ messages[messages.length - 1]?.text }}
      </template>
    </div>

    <div
      id="chatStream"
      ref="scrollEl"
      class="flex-1 overflow-y-auto px-4 sm:px-6 py-4 space-y-4 sm:space-y-5 w-full max-w-[700px] mx-auto chat-scroll-mask"
      @scroll="onScroll"
    >
      <div v-if="messages.length === 0" class="flex flex-col items-start" aria-label="Connecting">
        <div
          v-if="status !== 'error'"
          class="bg-white px-5 py-4 rounded-[26px] max-w-[85%] sm:max-w-[75%] shadow-md border border-ink/10 flex items-center space-x-2"
          aria-label="Connecting"
        >
          <span class="w-12 h-2.5 rounded-full bg-border animate-pulse"></span>
          <span class="w-6 h-2.5 rounded-full bg-border animate-pulse [animation-delay:150ms]"></span>
          <span class="sr-only">Connecting…</span>
        </div>
      </div>

      <template v-else>
        <div v-for="msg in messages" :key="msg.id" class="w-full max-w-[680px] mx-auto">
          <template v-if="!msg.hidden">
            <!-- Kai: primary, high-contrast, larger -->
            <div v-if="msg.role !== 'user'" class="flex flex-col items-start">
              <div
                class="bg-white text-ink px-5 py-3.5 sm:px-6 sm:py-4 rounded-[24px] rounded-tl-[8px] max-w-[88%] sm:max-w-[85%] font-ui text-[17px] sm:text-lg leading-relaxed font-medium shadow-md border border-ink/10 transition-all duration-300 break-words relative"
                :class="msg.streaming ? 'ring-2 ring-coral/20' : ''"
              >
                <div class="chat-formatted">
                  <template v-for="(line, lIdx) in getChatLines(msg.text)" :key="lIdx">
                    <div v-if="line.kind === 'blank'" class="h-2" aria-hidden="true"></div>
                    <div
                      v-else
                      class="chat-line flex gap-1.5"
                      :class="line.kind === 'paragraph' ? '' : 'pl-1'"
                    >
                      <span v-if="line.marker" class="shrink-0 tabular-nums">{{ line.marker }}</span>
                      <span class="min-w-0 break-words">
                        <template v-for="(run, rIdx) in line.inline" :key="rIdx">
                          <strong v-if="run.bold" class="font-semibold">{{ run.text }}</strong>
                          <em v-else-if="run.italic">{{ run.text }}</em>
                          <span v-else>{{ run.text }}</span>
                        </template>
                      </span>
                    </div>
                  </template>
                </div>
              </div>
              <!-- Cut marker: the bubble was interrupted and the restart
                   continued here, so the "…" seam reads as one turn. -->
              <span
                v-if="msg.interrupted"
                class="mt-1 ml-1 text-xs font-semibold text-ink-muted"
                :aria-label="t('chat.interruptedContinued')"
              >{{ t('chat.interruptedContinued') }}</span>
            </div>

            <!-- User: distinct accent surface so the two voices are never
                 confused by position alone; width follows the content. -->
            <div v-else class="flex flex-col items-end">
              <div
                :id="'msg-' + msg.id"
                tabindex="-1"
                class="user-bubble bg-coral-soft text-ink px-4 py-3 sm:px-5 sm:py-3.5 rounded-[24px] rounded-tr-[8px] w-fit min-w-[8.5rem] max-w-[88%] sm:max-w-[85%] font-ui text-[15px] sm:text-base leading-relaxed font-normal shadow-2xs transition-all duration-300 break-words flex flex-col focus:outline-none focus:ring-2 focus:ring-coral/40"
                :class="[
                  msg.streaming ? 'is-streaming' : '',
                  isRecording ? 'opacity-70' : '',
                  isHighlighted(msg) ? 'ring-2 ring-coral/50' : '',
                ]"
                @mouseenter="emit('hover-correction', msg.id)"
                @mouseleave="emit('hover-correction', null)"
              >
                <div
                  v-if="msg.isVoice && !msg.text"
                  class="flex items-center space-x-2 py-0.5 text-[15px] font-ui text-ink-muted"
                  aria-label="Voice note"
                >
                  <svg class="w-5 h-5 text-coral shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
                    <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
                    <line x1="12" x2="12" y1="19" y2="22"></line>
                  </svg>
                  <span>{{ t('chat.voiceNote') }}</span>
                </div>

                <!-- Peekable indicator: the learner's own sentence with the
                     wrong words marked, then a chip that expands the corrected
                     sentence inline. The rule and examples stay in Live Notes. -->
                <template v-else-if="(msg.correction || (msg.analysis && msg.analysis.status === 'corrected')) && shouldShowFeedback">
                  <span class="sr-only">{{ t('correction.screenReader', { text: msg.text, count: correctionCountLabel(correctionCount(msg)) }) }}</span>
                  <div class="leading-relaxed" aria-hidden="true">
                    <template v-for="(part, pIdx) in getCorrectionSegments(msg).originalSegments" :key="'orig-' + pIdx">
                      <span v-if="!part.isError">{{ part.text }}</span>
                      <span v-else class="correction-mark">{{ part.text }}</span>
                    </template>
                  </div>
                  <button
                    type="button"
                    class="mt-1.5 inline-flex min-h-[44px] items-center gap-1.5 self-start text-xs font-bold rounded-full px-2.5 py-1 bg-white border border-coral/40 text-[#B3301A] hover:bg-coral-soft hover:border-coral/70 transition focus:outline-none focus:ring-2 focus:ring-coral/40"
                    :title="t('correction.chipHint')"
                    :aria-label="'See ' + correctionCountLabel(correctionCount(msg)) + ' in Live Notes'"
                    :aria-expanded="isPeekOpen(msg) ? 'true' : 'false'"
                    @click="togglePeek(msg.id)"
                  >
                    <span class="correction-chip">{{ correctionCountLabel(correctionCount(msg)) }}</span>
                    <span class="text-ink-muted font-semibold">{{ formatCategoryChip(msg) }}</span>
                    <svg class="w-3 h-3 shrink-0 transition-transform duration-150" :class="isPeekOpen(msg) ? 'rotate-90' : ''" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" aria-hidden="true">
                      <path d="m9 18 6-6-6-6" stroke-linecap="round" stroke-linejoin="round" />
                    </svg>
                  </button>
                  <!-- Inline peek: corrected sentence only, collapsed by default. -->
                  <div
                    v-if="isPeekOpen(msg)"
                    class="mt-1.5 w-full min-w-0 rounded-xl bg-white/80 border border-emerald-200/70 px-2.5 py-2 space-y-1.5 animate-fade-in"
                  >
                    <p class="text-xs font-bold uppercase tracking-wide text-ink-muted">{{ t('notes.better') }}</p>
                    <p class="text-[15px] sm:text-base leading-relaxed text-ink break-words">
                      <template v-for="(part, cIdx) in getCorrectionSegments(msg).correctedSegments" :key="'peek-' + cIdx">
                        <span v-if="!part.isChanged">{{ part.text }}</span>
                        <span v-else class="font-bold text-emerald-900 bg-emerald-50 px-0.5 rounded">{{ part.text }}</span>
                      </template>
                    </p>
                    <button
                      type="button"
                      class="min-h-[44px] text-xs font-semibold text-[#B3301A] hover:underline focus:outline-none focus:ring-2 focus:ring-coral/40 rounded px-0.5 py-0.5"
                      :aria-label="'Open full correction in Live Notes'"
                      @click="emit('seek-correction', msg.id)"
                    >
                      {{ t('notes.detailLink') }}
                    </button>
                  </div>
                </template>

                <!-- While recording: show plain text dimmed, no correction detail -->
                <template v-else-if="msg.correction || (msg.analysis && msg.analysis.status === 'corrected')">
                  <span class="opacity-70">{{ msg.text }}</span>
                </template>

                <template v-else>
                  <span>{{ msg.text }}</span>
                </template>

                <div
                  v-if="msg.streaming || msg.feedbackStatus === 'pending' || (msg.feedbackStatus === 'good' && !msg.correction) || msg.feedbackStatus === 'unavailable'"
                  class="self-end mt-1.5 pt-0.5 flex items-center min-h-[18px]"
                >
                  <div
                    v-if="msg.streaming || msg.feedbackStatus === 'pending'"
                    class="flex items-center gap-1.5 text-xs font-semibold text-ink-muted transition-opacity duration-200"
                    role="status"
                    aria-label="Checking grammar"
                  >
                    <svg class="w-3 h-3 animate-spin text-coral" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                      <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                      <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"></path>
                    </svg>
                    <span>{{ t('chat.checking') }}</span>
                  </div>
                  <!-- Neutral, not a pass. No verdict exists for this turn, so
                       the chip must not imply the sentence was correct. -->
                  <div
                    v-else-if="msg.feedbackStatus === 'unavailable'"
                    class="flex items-center gap-1 text-xs font-semibold text-ink-muted bg-surface-soft px-2 py-0.5 rounded-full border border-border/70"
                    :title="t('chat.feedbackUnavailableHint')"
                    :aria-label="t('chat.feedbackUnavailableHint')"
                  >
                    <svg class="w-3 h-3 text-ink-muted stroke-[2]" viewBox="0 0 24 24" fill="none" stroke="currentColor" aria-hidden="true">
                      <circle cx="12" cy="12" r="9" stroke-linecap="round" />
                      <path d="M12 8v5" stroke-linecap="round" />
                      <path d="M12 16.5v.01" stroke-linecap="round" />
                    </svg>
                    <span>{{ t('chat.feedbackUnavailable') }}</span>
                  </div>
                  <div
                    v-else-if="msg.feedbackStatus === 'good' && !msg.correction"
                    class="flex items-center gap-1 text-xs font-bold text-emerald-800 bg-emerald-50 px-2 py-0.5 rounded-full border border-emerald-300 transition-all duration-200"
                    :title="t('chat.looksGood')"
                    :aria-label="t('chat.looksGood')"
                  >
                    <svg class="w-3 h-3 text-emerald-700 stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                      <path d="M20 6 9 17l-5-5" stroke-linecap="round" stroke-linejoin="round" />
                    </svg>
                    <span>{{ t('chat.looksGood') }}</span>
                  </div>
                </div>
              </div>
            </div>
          </template>
        </div>

        <div
          v-if="status === 'speaking' && messages[messages.length - 1]?.role === 'user' && messages[messages.length - 1]?.text"
          class="flex flex-col items-start max-w-[680px] mx-auto"
          aria-label="Kai is speaking"
        >
          <div class="bg-white px-5 py-4 rounded-[26px] max-w-[88%] sm:max-w-[85%] shadow-md border border-ink/10 flex items-center space-x-2">
            <span class="w-12 h-2.5 rounded-full bg-border animate-pulse"></span>
            <span class="w-6 h-2.5 rounded-full bg-border animate-pulse [animation-delay:150ms]"></span>
            <span class="sr-only">{{ t('chat.speakingSkeleton', { persona: persona }) }}</span>
          </div>
        </div>

        <div class="h-10 sm:h-12 w-full shrink-0" aria-hidden="true"></div>
      </template>
    </div>

    <div class="shrink-0 flex items-center justify-center min-h-[38px] py-1.5 px-4 pointer-events-auto">
      <button
        v-if="showJump"
        type="button"
        class="px-4 py-1.5 bg-white/95 backdrop-blur-xs border border-border text-xs font-semibold text-ink rounded-full shadow-md hover:bg-white hover:border-coral/40 transition-all cursor-pointer flex items-center gap-1.5 focus:outline-none focus:ring-2 focus:ring-coral/40 animate-fade-in"
        aria-label="Jump to latest message"
        @click="jumpToLatest"
      >
        <span>Jump to latest</span>
        <svg class="w-3.5 h-3.5 text-coral stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
          <path d="M12 5v14M19 12l-7 7-7-7" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
    </div>
  </div>
</template>

<style scoped>
/* Wrong words in the learner's own sentence: a wavy underline (the universal
   "this is not right" mark) plus colour. Colour alone would fail WCAG 1.4.1. */
.correction-mark {
  text-decoration-line: underline;
  text-decoration-style: wavy;
  text-decoration-color: #c2331c; /* 5.4:1 on the coral-soft bubble */
  text-decoration-thickness: 2px;
  text-underline-offset: 3px;
  color: #a82a15; /* 6.3:1 on #FFF0EB */
  font-weight: 600;
}

/* Streaming user bubble: a coral gradient ring sweeps around the bubble while
   the transcript is still arriving, echoing the live "generating" edge on
   assistant bubbles without adding a static left border. */
.user-bubble {
  position: relative;
}

.user-bubble.is-streaming {
  box-shadow: 0 0 14px rgba(255, 101, 74, 0.18);
}

.user-bubble.is-streaming::before {
  content: '';
  position: absolute;
  inset: -2px;
  border-radius: inherit;
  padding: 2px;
  background: linear-gradient(
    110deg,
    #ff654a 0%,
    #ffb199 25%,
    #ffe58a 50%,
    #ffb199 75%,
    #ff654a 100%
  );
  background-size: 300% 300%;
  -webkit-mask:
    linear-gradient(#000 0 0) content-box,
    linear-gradient(#000 0 0);
  -webkit-mask-composite: xor;
  mask:
    linear-gradient(#000 0 0) content-box,
    linear-gradient(#000 0 0);
  mask-composite: exclude;
  animation: user-stream-sheen 2.4s linear infinite;
  pointer-events: none;
}

@keyframes user-stream-sheen {
  from {
    background-position: 0% 50%;
  }
  to {
    background-position: 200% 50%;
  }
}

@media (prefers-reduced-motion: reduce) {
  .animate-pulse,
  .animate-spin,
  .user-bubble.is-streaming::before {
    animation: none !important;
  }
}
</style>
