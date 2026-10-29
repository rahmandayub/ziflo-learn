<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'

const props = withDefaults(
  defineProps<{ messages: ChatMsg[]; persona?: string; status?: string }>(),
  { persona: 'Kai', status: 'idle' }
)

const scrollEl = ref<HTMLElement | null>(null)
const showJump = ref(false)
// Auto-scroll only when already pinned near the bottom (48px), so reading
// history is never yanked. Tracks pin state on scroll; new messages scroll
// only if the user was pinned when they arrived.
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
  <div class="relative flex-1 flex flex-col min-h-0">
    <div
      id="chatStream"
      ref="scrollEl"
      class="flex-1 overflow-y-auto py-4 space-y-4 pr-1 chat-scroll-mask"
      @scroll="onScroll"
    >
      <!-- Connecting / loading skeleton while the first Kai bubble streams in -->
      <div v-if="messages.length === 0" class="flex items-start space-x-3" aria-label="Connecting">
        <div class="w-8 h-8 rounded-xl bg-slate-900 text-white font-bold text-xs flex items-center justify-center shrink-0 shadow-xs border border-slate-700/40 select-none mt-1">
          {{ (persona || 'Kai').charAt(0).toUpperCase() }}
        </div>
        <div class="bg-white px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] shadow-sm border border-slate-200/60 flex items-center space-x-1.5" aria-label="Connecting">
          <span class="w-12 h-2.5 rounded-full bg-slate-200 animate-pulse"></span>
          <span class="w-6 h-2.5 rounded-full bg-slate-200 animate-pulse [animation-delay:150ms]"></span>
          <span class="sr-only">Connecting…</span>
        </div>
      </div>

      <template v-else>
        <div v-for="msg in messages" :key="msg.id">
          <!-- Kai / system bubble -->
          <div v-if="msg.role !== 'user'" class="flex items-start space-x-3">
            <div
              class="w-8 h-8 rounded-xl bg-slate-900 text-white font-bold text-xs flex items-center justify-center shrink-0 shadow-xs border border-slate-700/40 select-none mt-1"
            >
              {{ (persona || 'Kai').charAt(0).toUpperCase() }}
            </div>
            <div
              class="bg-white text-slate-800 px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] text-sm leading-relaxed shadow-sm border transition-all duration-300 break-words"
              :class="msg.streaming ? 'border-teal-400/80 ring-2 ring-teal-500/10' : 'border-slate-200/60'"
            >
              {{ msg.text }}
            </div>
          </div>
          <!-- User bubble -->
          <div v-else class="flex items-end justify-end space-x-3">
            <div
              class="bg-blue-100/80 text-blue-900 border px-4 py-3 rounded-2xl rounded-br-sm max-w-[85%] sm:max-w-[70%] text-sm leading-relaxed shadow-sm transition-all duration-300 break-words"
              :class="msg.streaming ? 'border-blue-400/80 ring-2 ring-blue-500/10' : 'border-blue-200/60'"
            >
              <!-- Voice message without text transcription -->
              <div
                v-if="msg.isVoice && !msg.text"
                class="flex items-center space-x-2 py-0.5 px-0.5 text-xs font-medium text-blue-900"
                aria-label="Voice note"
              >
                <svg class="w-3.5 h-3.5 text-blue-600 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
                  <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
                  <line x1="12" x2="12" y1="19" y2="22"></line>
                </svg>
                <span>Voice note</span>
                <span v-if="msg.streaming" class="flex space-x-1 items-center ml-1">
                  <span class="w-1.5 h-1.5 rounded-full bg-blue-600 animate-pulse"></span>
                  <span class="w-1.5 h-1.5 rounded-full bg-blue-600 animate-pulse [animation-delay:150ms]"></span>
                  <span class="w-1.5 h-1.5 rounded-full bg-blue-600 animate-pulse [animation-delay:300ms]"></span>
                </span>
              </div>
              <!-- Text content (typed or transcribed) -->
              <template v-else>
                {{ msg.text }}
              </template>
            </div>
          </div>
        </div>

        <!-- Skeleton while Kai is speaking before transcript arrives -->
        <div
          v-if="status === 'speaking' && messages[messages.length - 1]?.role === 'user'"
          class="flex items-start space-x-3"
          aria-label="Kai is speaking"
        >
          <div class="w-8 h-8 rounded-xl bg-slate-900 text-white font-bold text-xs flex items-center justify-center shrink-0 shadow-xs border border-slate-700/40 select-none mt-1">
            {{ (persona || 'Kai').charAt(0).toUpperCase() }}
          </div>
          <div class="bg-white px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] shadow-sm border border-slate-200/60 flex items-center space-x-1.5">
            <span class="w-12 h-2.5 rounded-full bg-slate-200 animate-pulse"></span>
            <span class="w-6 h-2.5 rounded-full bg-slate-200 animate-pulse [animation-delay:150ms]"></span>
            <span class="sr-only">Kai is speaking…</span>
          </div>
        </div>
      </template>
    </div>

    <!-- Jump-to-latest pill: shown only when unpinned -->
    <button
      v-if="showJump"
      type="button"
      class="absolute bottom-3 left-1/2 -translate-x-1/2 px-3.5 py-1.5 bg-white border border-slate-200 text-xs font-semibold text-slate-600 rounded-full shadow-sm hover:bg-slate-50 transition"
      @click="jumpToLatest"
    >
      Jump to latest ↓
    </button>
  </div>
</template>
