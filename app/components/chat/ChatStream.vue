<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { useSavedCorrections } from '~/composables/useSavedCorrections'
import { getGrammarExplanation, type GrammarExplanation } from '~/utils/grammarExplanation'
import { splitFullCorrection } from '~/utils/analysisValidator'

const props = withDefaults(
  defineProps<{ messages: ChatMsg[]; persona?: string; status?: string }>(),
  { persona: 'Kai', status: 'idle' }
)

const { isSaved, toggle } = useSavedCorrections()

const scrollEl = ref<HTMLElement | null>(null)
const showJump = ref(false)
let pinned = true

// Expanded explanation state per message ID
const expandedTips = ref<Record<number, boolean>>({})
// Language toggle per message ID: true = Bahasa Indonesia, false = English
const isIndo = ref<Record<number, boolean>>({})

const toggleTip = (id: number) => {
  expandedTips.value[id] = !expandedTips.value[id]
}

const toggleLang = (id: number) => {
  isIndo.value[id] = !isIndo.value[id]
}

const dismissTip = (msg: ChatMsg) => {
  msg.feedbackDismissed = true
  expandedTips.value[msg.id] = false
}

const isMsgSaved = (msg: ChatMsg): boolean => {
  if (msg.analysis && msg.analysis.errors.length > 0) {
    return isSaved(msg.analysis.original, msg.analysis.corrected_full)
  }
  if (!msg.correction) return false
  return isSaved(msg.correction.original, msg.correction.replacement)
}

const autoCollapseOlderTips = () => {
  const correctedMsgs = props.messages.filter(
    (m) => m.role === 'user' && (m.correction || (m.analysis && m.analysis.status === 'corrected')) && m.feedback
  )
  if (correctedMsgs.length > 1) {
    const latestId = correctedMsgs[correctedMsgs.length - 1].id
    for (const m of correctedMsgs) {
      if (m.id !== latestId && expandedTips.value[m.id]) {
        expandedTips.value[m.id] = false
      }
    }
  }
}

const toggleSaveMsg = (msg: ChatMsg) => {
  if (!msg.correction && !msg.analysis) return
  const exp = getExplanation(msg)
  const orig = msg.analysis?.original || msg.correction?.original || msg.text
  const corr = msg.analysis?.corrected_full || msg.correction?.replacement || ''
  toggle({
    original: orig,
    corrected: corr,
    explanation: exp.rule,
    explanationId: exp.ruleId,
  })
}

const getExplanation = (msg: ChatMsg): GrammarExplanation => {
  if (msg.analysis && msg.analysis.errors.length > 0) {
    const err = msg.analysis.errors[0]
    return {
      rule: err.rule || msg.feedback || 'Grammar correction',
      ruleId: err.rule_id_hint || err.rule || msg.feedback || 'Koreksi tata bahasa',
      correctExample: err.example_correct || msg.analysis.corrected_full,
      incorrectExample: err.example_incorrect || msg.text,
    }
  }
  return getGrammarExplanation(
    msg.correction?.original,
    msg.correction?.replacement,
    msg.feedback,
    msg.text
  )
}

const getCorrectionSegments = (msg: ChatMsg) => {
  if (msg.analysis && msg.analysis.errors.length > 0) {
    return splitFullCorrection(msg.text, msg.analysis.corrected_full, msg.analysis.errors)
  }
  const orig = msg.correction?.original || ''
  const repl = msg.correction?.replacement || ''
  const dummyErrors = orig && repl ? [{
    span_original: orig,
    span_corrected: repl,
    category: (msg.correction?.category || 'other') as any,
    rule: msg.feedback || '',
    example_correct: repl,
    example_incorrect: orig,
  }] : []
  const correctedFull = repl && msg.text.includes(orig) ? msg.text.replace(orig, repl) : (repl || msg.text)
  return splitFullCorrection(msg.text, correctedFull, dummyErrors)
}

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

const splitCorrection = (text: string, original?: string): { text: string; isMatch: boolean }[] => {
  if (!original) return [{ text: text || '', isMatch: false }]
  const escaped = original.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const regex = new RegExp(`\\b(${escaped})\\b`, 'g')
  const parts: { text: string; isMatch: boolean }[] = []
  let lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = regex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parts.push({ text: text.slice(lastIndex, match.index), isMatch: false })
    }
    parts.push({ text: match[1] ?? match[0], isMatch: true })
    lastIndex = regex.lastIndex
  }
  if (lastIndex < text.length) {
    parts.push({ text: text.slice(lastIndex), isMatch: false })
  }
  if (parts.length === 0) {
    return [{ text: text || '', isMatch: false }]
  }
  return parts
}

watch(
  () => props.messages,
  () => {
    autoCollapseOlderTips()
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
    <!-- Live announcement region for accessibility -->
    <div aria-live="polite" aria-atomic="true" class="sr-only">
      <template v-if="messages.length > 0">
        {{ messages[messages.length - 1]?.role === 'kai' ? 'Kai: ' : 'You: ' }}{{ messages[messages.length - 1]?.text }}
      </template>
    </div>

    <div
      id="chatStream"
      ref="scrollEl"
      class="flex-1 overflow-y-auto px-4 sm:px-6 py-4 space-y-4 sm:space-y-6 w-full max-w-[860px] mx-auto chat-scroll-mask"
      @scroll="onScroll"
    >
      <!-- Connecting / loading skeleton while the first Kai bubble streams in -->
      <div v-if="messages.length === 0" class="flex items-start space-x-3.5" aria-label="Connecting">
        <img
          src="/kai-avatar.png"
          alt="Kai"
          class="w-11 h-11 sm:w-13 sm:h-13 rounded-full object-cover shrink-0 select-none shadow-2xs mt-0.5 border border-border/80"
        />
        <div
          class="bg-surface-soft px-5 py-4 rounded-[26px] max-w-[85%] sm:max-w-[75%] shadow-2xs border border-border/40 flex items-center space-x-2"
          aria-label="Connecting"
        >
          <span class="w-12 h-2.5 rounded-full bg-border animate-pulse"></span>
          <span class="w-6 h-2.5 rounded-full bg-border animate-pulse [animation-delay:150ms]"></span>
          <span class="sr-only">Connecting…</span>
        </div>
      </div>

      <template v-else>
        <div v-for="msg in messages" :key="msg.id">
          <template v-if="!msg.hidden">
            <!-- Kai message bubble -->
            <div v-if="msg.role !== 'user'" class="flex items-start space-x-3 sm:space-x-3.5">
              <img
                src="/kai-avatar.png"
                alt="Kai"
                class="w-10 h-10 sm:w-12 sm:h-12 rounded-full object-cover shrink-0 select-none shadow-2xs mt-0.5 border border-border/80"
              />
              <div
                class="bg-surface-soft text-ink px-5 py-3.5 sm:px-6 sm:py-4 rounded-[24px] sm:rounded-[30px] max-w-[85%] sm:max-w-[78%] font-ui text-base sm:text-lg md:text-[19px] leading-relaxed font-normal shadow-2xs border border-border/40 transition-all duration-300 break-words relative"
                :class="msg.streaming ? 'ring-2 ring-coral/20' : ''"
              >
                <span>{{ msg.text }}</span>
              </div>
            </div>

            <!-- User message bubble -->
            <div v-else class="flex flex-col items-end space-y-2">
              <div
                :id="'msg-' + msg.id"
                tabindex="-1"
                class="bg-surface text-ink border border-border px-5 py-3.5 sm:px-6 sm:py-4 rounded-[24px] sm:rounded-[30px] max-w-[88%] sm:max-w-[80%] font-ui text-base sm:text-lg md:text-[19px] leading-relaxed font-normal shadow-2xs transition-all duration-300 break-words flex flex-col focus:outline-none"
                :class="msg.streaming ? 'border-coral/60 ring-2 ring-coral/10' : ''"
              >
                <!-- Voice message without text transcription -->
                <div
                  v-if="msg.isVoice && !msg.text"
                  class="flex items-center space-x-2 py-0.5 text-base sm:text-lg font-ui text-ink-muted"
                  aria-label="Voice note"
                >
                  <svg class="w-5 h-5 text-coral shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
                    <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
                    <line x1="12" x2="12" y1="19" y2="22"></line>
                  </svg>
                  <span>Voice note</span>
                  <span v-if="msg.streaming" class="flex space-x-1 items-center ml-1.5">
                    <span class="w-1.5 h-1.5 rounded-full bg-coral animate-pulse"></span>
                    <span class="w-1.5 h-1.5 rounded-full bg-coral animate-pulse [animation-delay:150ms]"></span>
                    <span class="w-1.5 h-1.5 rounded-full bg-coral animate-pulse [animation-delay:300ms]"></span>
                  </span>
                </div>

                <!-- Message with non-overlapping grammar correction -->
                <template v-else-if="msg.correction || (msg.analysis && msg.analysis.status === 'corrected')">
                  <span class="sr-only">Original: {{ msg.text }}. Corrected sentence: {{ getCorrectionSegments(msg).correctedFull }}</span>
                  <!-- Original utterance with struck-through error (single treatment: muted text with single strikethrough, no filled background, inline for punctuation attachment) -->
                  <div class="leading-relaxed text-ink" aria-hidden="true">
                    <template v-for="(part, pIdx) in getCorrectionSegments(msg).originalSegments" :key="'orig-' + pIdx">
                      <span v-if="!part.isError">{{ part.text }}</span>
                      <span v-else class="line-through decoration-rose-400 text-ink-muted font-normal inline">{{ part.text }}</span>
                    </template>
                  </div>

                  <!-- Dedicated, non-overlapping corrected display below (neutral dark text with changed spans in bold success-green) -->
                  <div class="mt-2 pt-1.5 border-t border-border/80 flex flex-col gap-0.5 w-full" aria-hidden="true">
                    <div class="flex items-center gap-1.5 text-xs font-bold text-emerald-700 uppercase tracking-wider">
                      <svg class="w-3.5 h-3.5 stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                        <path d="M20 6 9 17l-5-5" stroke-linecap="round" stroke-linejoin="round" />
                      </svg>
                      <span>Corrected</span>
                    </div>
                    <div class="text-sm sm:text-base text-ink leading-relaxed font-normal">
                      <template v-for="(part, pIdx) in getCorrectionSegments(msg).correctedSegments" :key="'corr-' + pIdx">
                        <span v-if="!part.isChanged">{{ part.text }}</span>
                        <span v-else class="text-emerald-700 font-bold inline">{{ part.text }}</span>
                      </template>
                    </div>
                  </div>
                </template>

                <!-- Standard text message -->
                <template v-else>
                  <span>{{ msg.text }}</span>
                </template>

                <!-- Code-switching UI indicator (Priority 6.1) -->
                <div
                  v-if="msg.nonEnglishSegment"
                  class="mt-2 pt-1.5 border-t border-border/60 flex items-center gap-1.5 text-xs font-medium text-amber-900 bg-amber-50 px-2.5 py-1 rounded-lg"
                >
                  <span class="font-bold text-amber-700">Translate:</span>
                  <span>"{{ msg.nonEnglishSegment.english }}"</span>
                </div>

                <!-- Integrated Grammar Tip Section inside Correction Bubble (Priority 2) -->
                <div
                  v-if="msg.feedback && !msg.feedbackDismissed"
                  class="mt-3 pt-2.5 border-t border-amber-200/50 flex flex-col gap-2 w-full text-left"
                >
                  <div class="bg-amber-50/60 rounded-xl p-3 border border-amber-200/70 w-full space-y-2.5">
                    <!-- Row 1: Lightbulb + full-width rule text -->
                    <div class="flex items-start gap-2 min-w-0 w-full">
                      <span class="text-base select-none shrink-0 mt-0.5" aria-hidden="true">💡</span>
                      <p class="text-xs sm:text-[13px] font-semibold text-ink leading-relaxed break-words flex-1">
                        {{ msg.feedback }}
                      </p>
                    </div>

                    <!-- Row 2: Action buttons (Why?, Save, Got it) wrapping naturally with >=44px hit targets -->
                    <div class="flex flex-wrap items-center justify-end gap-2 pt-1 border-t border-amber-200/40">
                      <!-- Why? accordion toggle button -->
                      <button
                        type="button"
                        class="min-h-[44px] min-w-[44px] px-3 py-2 rounded-full text-xs font-semibold bg-white hover:bg-slate-50 text-ink border border-amber-300 shadow-2xs transition flex items-center justify-center gap-1 focus:outline-none focus:ring-2 focus:ring-coral/40 cursor-pointer"
                        :aria-expanded="expandedTips[msg.id] ? 'true' : 'false'"
                        :aria-controls="'tip-exp-' + msg.id"
                        @click="toggleTip(msg.id)"
                      >
                        <span>{{ expandedTips[msg.id] ? 'Hide' : 'Why?' }}</span>
                        <svg
                          class="w-3.5 h-3.5 transition-transform duration-200"
                          :class="expandedTips[msg.id] ? 'rotate-180' : ''"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="2"
                        >
                          <path d="m6 9 6 6 6-6" stroke-linecap="round" stroke-linejoin="round"/>
                        </svg>
                      </button>

                      <!-- Save bookmark button -->
                      <button
                        type="button"
                        class="min-h-[44px] min-w-[44px] px-3 py-2 rounded-full text-xs font-semibold border transition flex items-center justify-center gap-1.5 shadow-2xs focus:outline-none focus:ring-2 focus:ring-coral/40 cursor-pointer"
                        :class="isMsgSaved(msg) ? 'bg-coral text-white border-coral' : 'bg-white hover:bg-slate-50 text-ink border-amber-300'"
                        :title="isMsgSaved(msg) ? 'Remove saved correction' : 'Save correction for later'"
                        :aria-label="isMsgSaved(msg) ? 'Remove saved correction' : 'Save correction for later'"
                        :aria-pressed="isMsgSaved(msg) ? 'true' : 'false'"
                        @click="toggleSaveMsg(msg)"
                      >
                        <svg
                          class="w-4 h-4 stroke-[2]"
                          :class="isMsgSaved(msg) ? 'fill-current' : 'fill-none'"
                          viewBox="0 0 24 24"
                          stroke="currentColor"
                        >
                          <path d="m19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z"/>
                        </svg>
                        <span>{{ isMsgSaved(msg) ? 'Saved' : 'Save' }}</span>
                      </button>

                      <!-- Got it dismiss button (WCAG AA contrast: text-ink-muted hover:text-ink font-semibold) -->
                      <button
                        type="button"
                        class="min-h-[44px] px-3.5 py-2 rounded-full text-xs font-semibold text-ink-muted hover:text-ink hover:bg-black/5 transition flex items-center justify-center focus:outline-none focus:ring-2 focus:ring-coral/40 cursor-pointer"
                        title="Got it - dismiss this tip"
                        aria-label="Got it - dismiss this tip"
                        @click="dismissTip(msg)"
                      >
                        Got it
                      </button>
                    </div>

                    <!-- Expandable Explanation Card with Indonesian Toggle (Accordion) -->
                    <div
                      v-if="expandedTips[msg.id]"
                      :id="'tip-exp-' + msg.id"
                      class="w-full bg-[#FFFBF0] border border-amber-200/90 rounded-xl p-3.5 sm:p-4 shadow-2xs text-ink space-y-2.5 font-ui mt-2 transition-all"
                    >
                      <div class="flex items-center justify-between border-b border-amber-200/60 pb-2">
                        <span class="text-xs uppercase font-bold tracking-wider text-amber-900">Grammar Explanation</span>
                        <button
                          type="button"
                          class="text-xs font-semibold text-coral hover:text-[#D9381E] underline cursor-pointer focus:outline-none"
                          @click="toggleLang(msg.id)"
                        >
                          {{ isIndo[msg.id] ? 'Show in English' : 'Show in Bahasa Indonesia' }}
                        </button>
                      </div>

                      <!-- Explanation Rule text -->
                      <p class="text-xs sm:text-sm text-ink leading-relaxed font-normal">
                        {{ isIndo[msg.id] ? getExplanation(msg).ruleId : getExplanation(msg).rule }}
                      </p>

                      <!-- One Correct and One Incorrect Example -->
                      <div class="space-y-2 pt-1">
                        <div class="flex items-start gap-2 text-xs sm:text-sm text-emerald-950 bg-emerald-50/90 p-2.5 rounded-lg border border-emerald-200/80">
                          <span class="font-bold text-emerald-700 shrink-0 select-none">✓ Correct:</span>
                          <span class="font-medium">{{ getExplanation(msg).correctExample }}</span>
                        </div>
                        <div class="flex items-start gap-2 text-xs sm:text-sm text-rose-950 bg-rose-50/90 p-2.5 rounded-lg border border-rose-200/80">
                          <span class="font-bold text-rose-700 shrink-0 select-none">✗ Incorrect:</span>
                          <span class="line-through decoration-rose-500 font-medium">{{ getExplanation(msg).incorrectExample }}</span>
                        </div>
                      </div>
                    </div>
                  </div>
                </div>

                <!-- Feedback status indicator on user bubble -->
                <div
                  v-if="msg.streaming || msg.feedbackStatus === 'pending' || (msg.feedbackStatus === 'good' && !msg.correction)"
                  class="self-end mt-1.5 pt-0.5 flex items-center min-h-[18px]"
                >
                  <!-- Pending state: subtle spinner / checking -->
                  <div
                    v-if="msg.streaming || msg.feedbackStatus === 'pending'"
                    class="flex items-center gap-1.5 text-[11px] font-medium text-ink-muted transition-opacity duration-200"
                    role="status"
                    aria-label="Checking grammar"
                  >
                    <svg class="w-3 h-3 animate-spin text-coral" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                      <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                      <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z"></path>
                    </svg>
                    <span>Checking…</span>
                  </div>

                  <!-- Good state: subtle checkmark -->
                  <div
                    v-else-if="msg.feedbackStatus === 'good' && !msg.correction"
                    class="flex items-center gap-1 text-[11px] font-medium text-emerald-800 bg-emerald-50/80 px-2 py-0.5 rounded-full border border-emerald-200/70 transition-all duration-200"
                    title="Looks good"
                    aria-label="Looks good"
                  >
                    <svg class="w-3 h-3 text-emerald-600 stroke-[2.5]" viewBox="0 0 24 24" fill="none" stroke="currentColor">
                      <path d="M20 6 9 17l-5-5" stroke-linecap="round" stroke-linejoin="round" />
                    </svg>
                    <span>Looks good</span>
                  </div>
                </div>
              </div>
            </div>
          </template>
        </div>

        <!-- Skeleton while Kai is speaking before transcript arrives -->
        <div
          v-if="status === 'speaking' && messages[messages.length - 1]?.role === 'user' && messages[messages.length - 1]?.text"
          class="flex items-start space-x-3.5"
          aria-label="Kai is speaking"
        >
          <img
            src="/kai-avatar.png"
            alt="Kai"
            class="w-10 h-10 sm:w-12 sm:h-12 rounded-full object-cover shrink-0 select-none shadow-2xs mt-0.5 border border-border/80"
          />
          <div class="bg-surface-soft px-5 py-4 rounded-[26px] max-w-[85%] sm:max-w-[75%] shadow-2xs border border-border/40 flex items-center space-x-2">
            <span class="w-12 h-2.5 rounded-full bg-border animate-pulse"></span>
            <span class="w-6 h-2.5 rounded-full bg-border animate-pulse [animation-delay:150ms]"></span>
            <span class="sr-only">Kai is speaking…</span>
          </div>
        </div>

        <!-- Bottom spacer so final bubble is never clipped by gradient or controls -->
        <div class="h-10 sm:h-12 w-full shrink-0" aria-hidden="true"></div>
      </template>
    </div>

    <!-- Jump-to-latest row: centered in layout flow just above bottom controls with >=12px clearance, never overlaying message text -->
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
