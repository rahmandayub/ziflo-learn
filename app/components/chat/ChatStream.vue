<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{ messages: ChatMsg[]; persona?: string; status?: string }>(),
  { persona: 'Kai', status: 'idle' }
)

const scrollEl = ref<HTMLElement | null>(null)
const showJump = ref(false)
let pinned = true

const PIN_THRESHOLD_PX = 48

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

const splitCorrection = (text: string, original: string) => {
  const escaped = original.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const regex = new RegExp(`\\b(${escaped})\\b`, 'g')
  const parts: { text: string; isMatch: boolean }[] = []
  let lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = regex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parts.push({ text: text.slice(lastIndex, match.index), isMatch: false })
    }
    parts.push({ text: match[1], isMatch: true })
    lastIndex = regex.lastIndex
  }
  if (lastIndex < text.length) {
    parts.push({ text: text.slice(lastIndex), isMatch: false })
  }
  return parts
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
    <div
      id="chatStream"
      ref="scrollEl"
      class="flex-1 overflow-y-auto px-4 sm:px-6 py-4 space-y-4 sm:space-y-5 w-full max-w-[860px] mx-auto chat-scroll-mask"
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
        <div v-for="(msg, index) in messages" :key="msg.id">
          <!-- Kai message bubble -->
          <div v-if="msg.role !== 'user'" class="flex items-start space-x-3 sm:space-x-3.5">
            <img
              src="/kai-avatar.png"
              alt="Kai"
              class="w-10 h-10 sm:w-12 sm:h-12 rounded-full object-cover shrink-0 select-none shadow-2xs mt-0.5 border border-border/80"
            />
            <div
              class="bg-surface-soft text-ink px-5 py-3.5 sm:px-6 sm:py-4 rounded-[24px] sm:rounded-[30px] max-w-[85%] sm:max-w-[78%] font-display text-lg sm:text-xl md:text-[22px] leading-[1.35] font-normal shadow-2xs border border-border/40 transition-all duration-300 break-words relative"
              :class="msg.streaming ? 'ring-2 ring-coral/20' : ''"
            >
              <span>{{ msg.text }}</span>

              <!-- Speaker/Replay Audio Icon -->
              <button
                v-if="msg.showAudioIcon || (!msg.streaming && index === messages.length - 1 && msg.role === 'kai')"
                type="button"
                class="inline-flex items-center ml-2 text-ink/40 hover:text-ink transition cursor-pointer align-middle p-1 rounded-full hover:bg-black/5"
                title="Replay audio"
                aria-label="Replay audio"
              >
                <svg
                  class="w-4 h-4 sm:w-5 sm:h-5 inline stroke-[2]"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon>
                  <path d="M15.54 8.46a5 5 0 0 1 0 7.07"></path>
                  <path d="M19.07 4.93a10 10 0 0 1 0 14.14"></path>
                </svg>
              </button>
            </div>
          </div>

          <!-- User message bubble -->
          <div v-else class="flex flex-col items-end space-y-2">
            <div
              class="bg-surface text-ink border border-border px-5 py-3.5 sm:px-6 sm:py-4 rounded-[24px] sm:rounded-[30px] max-w-[88%] sm:max-w-[80%] font-display text-lg sm:text-xl md:text-[22px] leading-[1.38] font-normal shadow-2xs transition-all duration-300 break-words"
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

              <!-- Message with inline grammar correction annotation -->
              <template v-else-if="msg.correction">
                <template v-for="(part, pIdx) in splitCorrection(msg.text, msg.correction.original)" :key="pIdx">
                  <span v-if="!part.isMatch">{{ part.text }}</span>
                  <span
                    v-else
                    class="relative inline-block mx-1 mt-2"
                  >
                    <!-- Floating coral annotated correction with downward arrow -->
                    <span
                      class="absolute -top-6 sm:-top-7 left-1/2 -translate-x-1/2 flex flex-col items-center pointer-events-none select-none"
                      aria-hidden="true"
                    >
                      <span class="text-coral text-xs sm:text-[13px] font-sans font-medium tracking-tight whitespace-nowrap rotate-[-3deg]">
                        {{ msg.correction.replacement }}
                      </span>
                      <svg
                        class="w-2.5 h-2.5 text-coral -mt-0.5"
                        viewBox="0 0 12 12"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="2"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      >
                        <path d="M6 1v8M3 6l3 3 3-3" />
                      </svg>
                    </span>

                    <!-- Strikethrough superseded original word -->
                    <span class="line-through text-correction-muted decoration-coral decoration-1">
                      {{ part.text }}
                    </span>
                    <span class="sr-only">({{ part.text }} corrected to {{ msg.correction.replacement }})</span>
                  </span>
                </template>
              </template>

              <!-- Standard text message -->
              <template v-else>
                {{ msg.text }}
              </template>
            </div>

            <!-- Supportive Yellow Learning Feedback Chip -->
            <div
              v-if="msg.feedback"
              class="bg-yellow text-ink px-3.5 py-1.5 sm:px-4 sm:py-2 rounded-full inline-flex items-center space-x-1.5 text-xs sm:text-[13px] font-ui font-medium shadow-2xs self-end border border-[#f5dc82]"
            >
              <span class="text-sm select-none">💡</span>
              <span>{{ msg.feedback }}</span>
              <span class="text-ink font-bold ml-1">✓</span>
            </div>
          </div>
        </div>

        <!-- Skeleton while Kai is speaking before transcript arrives -->
        <div
          v-if="status === 'speaking' && messages[messages.length - 1]?.role === 'user'"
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
      </template>
    </div>

    <!-- Jump-to-latest pill: shown only when unpinned -->
    <button
      v-if="showJump"
      type="button"
      class="absolute bottom-4 left-1/2 -translate-x-1/2 px-4 py-1.5 bg-white border border-border text-xs font-semibold text-ink-muted rounded-full shadow-xs hover:bg-slate-50 transition cursor-pointer"
      @click="jumpToLatest"
    >
      Jump to latest ↓
    </button>
  </div>
</template>
