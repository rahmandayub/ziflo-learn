<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { splitFullCorrection } from '~/utils/analysisValidator'

const props = withDefaults(
  defineProps<{
    messages: ChatMsg[]
    persona?: string
    status?: string
    screenState?: string
    hintOpen?: boolean
  }>(),
  { persona: 'Kai', status: 'idle', screenState: '', hintOpen: false }
)

const emit = defineEmits<{
  (e: 'seek-correction', id: number): void
}>()

const scrollEl = ref<HTMLElement | null>(null)
const showJump = ref(false)
let pinned = true

const isRecording = computed(() => props.screenState === 'recording')
// Single transient card in center: feedback hides while recording or while hint panel is open.
const shouldShowFeedback = computed(() => !isRecording.value && !props.hintOpen)

// Kai translation toggle (frontend-only): labeled control with active state.
const kaiTranslated = ref<Record<number, boolean>>({})
const toggleKaiTranslate = (id: number) => {
  kaiTranslated.value[id] = !kaiTranslated.value[id]
}
const latestKaiId = computed(() => {
  const kais = props.messages.filter((m) => m.role !== 'user' && !m.hidden)
  return kais.length ? kais[kais.length - 1].id : null
})

const formatCategoryChip = (msg: ChatMsg): string => {
  const raw = msg.analysis?.errors[0]?.category || msg.correction?.category || 'grammar'
  return raw.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase())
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

watch(
  () => props.messages,
  () => {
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
                <span>{{ msg.text }}</span>
                <!-- Translate control under latest AI message -->
                <div v-if="msg.id === latestKaiId" class="mt-2 pt-2 border-t border-border/60">
                  <button
                    type="button"
                    class="inline-flex items-center gap-1.5 text-xs font-semibold px-2.5 py-1.5 rounded-full border transition focus:outline-none focus:ring-2 focus:ring-coral/40"
                    :class="kaiTranslated[msg.id] ? 'bg-coral-soft border-coral/50 text-[#D9381E]' : 'bg-surface-soft border-border text-ink-muted hover:text-ink'"
                    :aria-pressed="kaiTranslated[msg.id] ? 'true' : 'false'"
                    title="Translate tutor's message to Indonesian"
                    :aria-label="kaiTranslated[msg.id] ? 'Hide Indonesian translation' : 'Translate tutor\u2019s message to Indonesian'"
                    @click="toggleKaiTranslate(msg.id)"
                  >
                    <svg class="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                      <path d="m5 8 6 6"/><path d="m4 14 6-6 2-3"/><path d="M2 5h12"/><path d="M7 2h1"/><path d="m22 22-5-10-5 10"/><path d="M14 18h6"/>
                    </svg>
                    <span>{{ kaiTranslated[msg.id] ? '✓ Terjemahkan' : 'Terjemahkan' }}</span>
                  </button>
                  <p v-if="kaiTranslated[msg.id]" class="mt-1.5 text-sm text-ink-muted italic leading-relaxed">
                    Terjemahan Indonesia akan tampil di sini (butuh backend). Gunakan Hint untuk arti cepat. 🌱
                  </p>
                </div>
              </div>
            </div>

            <!-- User: secondary, lighter -->
            <div v-else class="flex flex-col items-end">
              <div
                :id="'msg-' + msg.id"
                tabindex="-1"
                class="bg-surface-soft text-ink/90 border border-border/60 px-4 py-3 sm:px-5 sm:py-3.5 rounded-[24px] rounded-tr-[8px] max-w-[88%] sm:max-w-[85%] font-ui text-[15px] sm:text-base leading-relaxed font-normal shadow-2xs transition-all duration-300 break-words flex flex-col focus:outline-none focus:ring-2 focus:ring-coral/40"
                :class="[msg.streaming ? 'border-coral/60 ring-2 ring-coral/10' : '', isRecording ? 'opacity-70' : '']"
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
                  <span>Voice note</span>
                </div>

                <!-- Compact correction only: struck original → corrected + category chip -->
                <template v-else-if="(msg.correction || (msg.analysis && msg.analysis.status === 'corrected')) && shouldShowFeedback">
                  <span class="sr-only">Original: {{ msg.text }}. Corrected sentence: {{ getCorrectionSegments(msg).correctedFull }}</span>
                  <div class="leading-relaxed" aria-hidden="true">
                    <template v-for="(part, pIdx) in getCorrectionSegments(msg).originalSegments" :key="'orig-' + pIdx">
                      <span v-if="!part.isError">{{ part.text }}</span>
                      <span v-else class="line-through decoration-rose-400 text-ink-muted font-normal inline">{{ part.text }}</span>
                    </template>
                  </div>
                  <button
                    type="button"
                    class="mt-1.5 flex flex-col gap-1 w-full text-left rounded-lg px-1 -mx-1 py-0.5 hover:bg-white/60 transition focus:outline-none focus:ring-2 focus:ring-coral/40"
                    title="See explanation in Live Notes"
                    :aria-label="'See explanation for ' + formatCategoryChip(msg) + ' in Live Notes'"
                    @click="emit('seek-correction', msg.id)"
                  >
                    <span class="text-sm text-ink leading-relaxed">
                      <template v-for="(part, pIdx) in getCorrectionSegments(msg).correctedSegments" :key="'corr-' + pIdx">
                        <span v-if="!part.isChanged">{{ part.text }}</span>
                        <span v-else class="text-emerald-700 font-bold inline">{{ part.text }}</span>
                      </template>
                    </span>
                    <span class="correction-chip category-chip inline-flex self-start items-center px-2 py-0.5 rounded-full text-xs font-bold tracking-wide bg-white border border-border text-ink-muted">
                      {{ formatCategoryChip(msg) }}
                    </span>
                  </button>
                </template>

                <!-- While recording: show plain text dimmed, no correction detail -->
                <template v-else-if="msg.correction || (msg.analysis && msg.analysis.status === 'corrected')">
                  <span class="opacity-70">{{ msg.text }}</span>
                </template>

                <template v-else>
                  <span>{{ msg.text }}</span>
                </template>

                <div
                  v-if="msg.nonEnglishSegment"
                  class="mt-2 pt-1.5 border-t border-border/60 flex items-center gap-1.5 text-xs font-medium text-amber-900 bg-amber-50 px-2.5 py-1 rounded-lg"
                >
                  <span class="font-bold text-amber-700">Translate:</span>
                  <span>"{{ msg.nonEnglishSegment.english }}"</span>
                </div>

                <div
                  v-if="msg.streaming || msg.feedbackStatus === 'pending' || (msg.feedbackStatus === 'good' && !msg.correction)"
                  class="self-end mt-1.5 pt-0.5 flex items-center min-h-[18px]"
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
                    <span>Checking…</span>
                  </div>
                  <div
                    v-else-if="msg.feedbackStatus === 'good' && !msg.correction"
                    class="flex items-center gap-1 text-xs font-medium text-emerald-800 bg-emerald-50/80 px-2 py-0.5 rounded-full border border-emerald-200/70 transition-all duration-200"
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

        <div
          v-if="status === 'speaking' && messages[messages.length - 1]?.role === 'user' && messages[messages.length - 1]?.text"
          class="flex flex-col items-start max-w-[680px] mx-auto"
          aria-label="Kai is speaking"
        >
          <div class="bg-white px-5 py-4 rounded-[26px] max-w-[88%] sm:max-w-[85%] shadow-md border border-ink/10 flex items-center space-x-2">
            <span class="w-12 h-2.5 rounded-full bg-border animate-pulse"></span>
            <span class="w-6 h-2.5 rounded-full bg-border animate-pulse [animation-delay:150ms]"></span>
            <span class="sr-only">Kai is speaking…</span>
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
@media (prefers-reduced-motion: reduce) {
  .animate-pulse,
  .animate-spin {
    animation: none !important;
  }
}
</style>
