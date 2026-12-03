<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { splitFullCorrection } from '~/utils/analysisValidator'
import { formatChatText } from '~/utils/chatFormat'
import { correctionCountLabel, fixCountLabel } from '~/utils/correctionStore'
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
  { persona: 'Maya', status: 'idle', screenState: '', hintOpen: false, highlightId: null }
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

/* Quiet bubble: the marked sentence plus a subtle inline fix indicator.
 * Collapsing keeps the indicator flush with the text (zero extra vertical
 * lines); expanding reveals the corrected phrasing below a dashed proofread
 * seam with a semantic check — no nested card, no generic left border. */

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
        {{ messages[messages.length - 1]?.role === 'tutor' ? `${persona}: ` : 'You: ' }}{{ messages[messages.length - 1]?.text }}
      </template>
    </div>

    <div
      id="chatStream"
      ref="scrollEl"
      class="flex-1 overflow-y-auto px-4 sm:px-6 py-4 space-y-3.5 sm:space-y-4 w-full max-w-[700px] mx-auto chat-scroll-mask"
      @scroll="onScroll"
    >
      <div v-if="messages.length === 0" class="flex flex-col items-start" aria-label="Connecting">
        <div
          v-if="status !== 'error'"
          class="bg-white px-5 py-4 rounded-[22px] rounded-tl-[6px] max-w-[85%] sm:max-w-[75%] shadow-sm border border-ink/10 flex items-center space-x-2"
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
                class="bg-white text-ink px-5 py-3.5 sm:px-6 sm:py-4 rounded-[22px] rounded-tl-[6px] max-w-[88%] sm:max-w-[85%] font-ui text-[17px] sm:text-lg leading-relaxed font-medium shadow-sm border border-ink/10 transition-all duration-300 break-words relative"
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

            <!-- User: distinct warm accent surface aligned with Kai's corner language -->
            <div v-else class="flex flex-col items-end">
              <div
                :id="'msg-' + msg.id"
                tabindex="-1"
                class="user-bubble bg-coral-soft text-ink border border-coral/20 px-4 py-3 sm:px-5 sm:py-3.5 rounded-[22px] rounded-tr-[6px] w-fit min-w-[8.5rem] max-w-[88%] sm:max-w-[85%] font-ui text-[15px] sm:text-base leading-relaxed font-normal shadow-2xs transition-all duration-200 break-words flex flex-col focus:outline-none focus-visible:ring-2 focus-visible:ring-coral/40"
                :class="[
                  msg.streaming ? 'is-streaming' : '',
                  isRecording ? 'opacity-70' : '',
                  isHighlighted(msg) ? 'ring-2 ring-coral/45 border-coral/40' : '',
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

                <!-- Inline Quick Info disclosure: the learner's sentence stays
                     primary with wavy error marks and an inline-baseline fix
                     trigger (44px touch cushion via ::after, zero line-height
                     bloat). Expanding reveals the corrected phrasing below a
                     dashed seam (no nested card, no left border bar). -->
                <template v-else-if="(msg.correction || (msg.analysis && msg.analysis.status === 'corrected')) && shouldShowFeedback">
                  <span class="sr-only">{{ t('correction.screenReader', { text: msg.text, count: correctionCountLabel(correctionCount(msg)) }) }}</span>
                  <div class="leading-relaxed" aria-hidden="true">
                    <template v-for="(part, pIdx) in getCorrectionSegments(msg).originalSegments" :key="'orig-' + pIdx">
                      <span v-if="!part.isError">{{ part.text }}</span>
                      <span v-else class="correction-mark">{{ part.text }}</span>
                    </template>
                    <button
                      type="button"
                      class="correction-toggle relative inline-flex items-center gap-0.5 align-baseline ml-1 px-1.5 py-[2px] rounded-md text-xs leading-tight font-semibold text-[#9A2E1B] bg-coral/[0.08] hover:bg-coral/[0.16] hover:text-coral transition-colors cursor-pointer select-none focus:outline-none focus-visible:underline focus-visible:underline-offset-4 focus-visible:decoration-coral/60"
                      :class="isPeekOpen(msg) ? 'bg-coral/[0.16]' : ''"
                      :title="t('correction.chipHint')"
                      :aria-label="fixCountLabel(correctionCount(msg)) + '. ' + t('correction.chipHint')"
                      :aria-expanded="isPeekOpen(msg) ? 'true' : 'false'"
                      @click="togglePeek(msg.id)"
                    >
                      <span>{{ fixCountLabel(correctionCount(msg)) }}</span>
                      <svg
                        class="w-3.5 h-3.5 shrink-0 transition-transform duration-200"
                        :class="isPeekOpen(msg) ? 'rotate-180' : ''"
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="2.5"
                        aria-hidden="true"
                      >
                        <path d="m6 9 6 6 6-6" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                    </button>
                  </div>
                  <!-- Expanded Quick Info: flush proofread seam (no nested card or left border).
                       The corrected sentence itself links into Live Notes. -->
                  <Transition name="quick-info">
                    <div
                      v-if="isPeekOpen(msg)"
                      class="quick-info-panel mt-2 pt-2 border-t border-dashed border-coral/25"
                    >
                      <button
                        type="button"
                        class="group w-full min-w-0 min-h-[44px] flex items-center justify-between gap-2 text-left px-1 py-1 rounded-lg hover:bg-coral/[0.06] active:bg-coral/[0.1] transition-colors cursor-pointer focus:outline-none focus-visible:ring-2 focus-visible:ring-coral/40"
                        :aria-label="'Open full correction in Live Notes'"
                        @click="emit('seek-correction', msg.id)"
                      >
                        <svg
                          class="w-3.5 h-3.5 mt-[5px] self-start shrink-0 text-emerald-800"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="2.5"
                          aria-hidden="true"
                        >
                          <path d="M20 6 9 17l-5-5" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                        <span class="min-w-0 flex-1 text-[14.5px] sm:text-[15px] leading-relaxed text-ink/80 break-words">
                          <template v-for="(part, cIdx) in getCorrectionSegments(msg).correctedSegments" :key="'peek-' + cIdx">
                            <span v-if="!part.isChanged">{{ part.text }}</span>
                            <span v-else class="font-semibold text-emerald-950 bg-emerald-500/15 px-1 py-px rounded-[4px]">{{ part.text }}</span>
                          </template>
                        </span>
                        <svg
                          class="w-3.5 h-3.5 shrink-0 text-ink-muted/80 group-hover:text-coral transition-colors"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="2"
                          aria-hidden="true"
                        >
                          <path d="M7 17 17 7M7 7h10v10" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                      </button>
                    </div>
                  </Transition>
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
                  class="self-end mt-1 flex items-center min-h-[18px]"
                >
                  <div
                    v-if="msg.streaming || msg.feedbackStatus === 'pending'"
                    class="flex items-center gap-1.5 text-xs font-medium text-ink-muted transition-opacity duration-200"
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
                    class="flex items-center gap-1 text-xs font-medium text-ink-muted bg-surface-soft/90 px-2 py-px rounded-full border border-border/70"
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
                    class="flex items-center gap-1 text-xs font-semibold text-emerald-800 bg-emerald-50/85 px-2 py-px rounded-full border border-emerald-300 transition-all duration-200"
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
          <div class="bg-white px-5 py-4 rounded-[22px] rounded-tl-[6px] max-w-[88%] sm:max-w-[85%] shadow-sm border border-ink/10 flex items-center space-x-2">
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

/* Keep the collapsed Quick Info toggle compact inside line flow while
   guaranteeing a 44x44px touch cushion around it for mobile accessibility. */
.correction-toggle::after {
  content: '';
  position: absolute;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  min-width: 44px;
  min-height: 44px;
  width: 100%;
  height: 100%;
}

/* Smooth reveal for the expanded Quick Info annotation. */
.quick-info-enter-active,
.quick-info-leave-active {
  transition: opacity 0.18s ease-out, transform 0.18s ease-out;
}
.quick-info-enter-from,
.quick-info-leave-to {
  opacity: 0;
  transform: translateY(-4px);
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
  .quick-info-enter-active,
  .quick-info-leave-active {
    transition: none !important;
  }
}
</style>
