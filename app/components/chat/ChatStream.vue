<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMsg } from '~/composables/useLiveSession'
import { greetingFor } from '~/composables/useLiveSession'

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
      <!-- Connecting / reconnecting skeleton while the first Kai bubble streams in -->
      <div v-if="(status === 'connecting' || status === 'reconnecting') && messages.length === 0" class="flex items-start space-x-3" aria-label="Connecting">
        <div class="w-8 h-8 rounded-full bg-teal-100 flex items-center justify-center shrink-0 text-teal-800 font-bold text-xs mt-1 shadow-sm">
          {{ (persona || 'Kai').charAt(0).toUpperCase() }}
        </div>
        <div class="bg-white px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] shadow-sm border border-slate-200/60 flex items-center space-x-1.5" aria-label="Connecting">
          <span class="w-12 h-2.5 rounded-full bg-slate-200 animate-pulse"></span>
          <span class="w-6 h-2.5 rounded-full bg-slate-200 animate-pulse [animation-delay:150ms]"></span>
          <span class="sr-only">Connecting…</span>
        </div>
      </div>
      <!-- Empty state: static system greeting (idle / cleared list) -->
      <div v-else-if="messages.length === 0" class="flex items-start space-x-3">
        <div
          class="w-8 h-8 rounded-full bg-teal-100 flex items-center justify-center shrink-0 text-teal-800 font-bold text-xs mt-1 shadow-sm"
        >
          {{ (persona || 'Kai').charAt(0).toUpperCase() }}
        </div>
        <div
          class="bg-white text-slate-800 px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] text-sm leading-relaxed shadow-sm border border-slate-200/60 break-words"
        >
          {{ greetingFor(persona) }}
        </div>
      </div>

      <template v-else>
        <div v-for="msg in messages" :key="msg.id">
          <!-- Kai / system bubble -->
          <div v-if="msg.role !== 'user'" class="flex items-start space-x-3">
            <div
              class="w-8 h-8 rounded-full bg-teal-100 flex items-center justify-center shrink-0 text-teal-800 font-bold text-xs mt-1 shadow-sm"
            >
              {{ (persona || 'Kai').charAt(0).toUpperCase() }}
            </div>
            <div
              class="bg-white text-slate-800 px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] text-sm leading-relaxed shadow-sm border border-slate-200/60 break-words"
            >
              {{ msg.text }}<span
                v-if="msg.streaming"
                class="inline-block w-1 h-3.5 bg-slate-400 ml-1 align-middle animate-pulse"
                aria-hidden="true"
              ></span>
            </div>
          </div>
          <!-- User bubble -->
          <div v-else class="flex items-end justify-end space-x-3">
            <div
              class="bg-blue-100/80 text-blue-900 border border-blue-200/60 px-4 py-3 rounded-2xl rounded-br-sm max-w-[85%] sm:max-w-[70%] text-sm leading-relaxed shadow-sm break-words"
            >
              <!-- Minimalist Flat Audio Meter while recording / finalized voice without transcription -->
              <div
                v-if="msg.isVoice && !msg.text"
                class="flex items-center space-x-1 py-1 px-0.5"
                :aria-label="msg.streaming ? 'Recording voice' : 'Voice message'"
              >
                <span class="w-1 h-3 bg-blue-600 rounded-full" :class="msg.streaming ? 'animate-pulse' : 'opacity-70'"></span>
                <span class="w-1 h-4.5 bg-blue-600 rounded-full" :class="msg.streaming ? 'animate-pulse [animation-delay:150ms]' : 'opacity-70'"></span>
                <span class="w-1 h-2 bg-blue-600 rounded-full" :class="msg.streaming ? 'animate-pulse [animation-delay:300ms]' : 'opacity-70'"></span>
                <span class="w-1 h-3.5 bg-blue-600 rounded-full" :class="msg.streaming ? 'animate-pulse [animation-delay:75ms]' : 'opacity-70'"></span>
                <span class="text-xs font-medium text-blue-700 ml-2 tracking-tight">
                  {{ msg.streaming ? 'Listening' : 'Audio' }}
                </span>
              </div>
              <!-- Text content (typed or transcribed) -->
              <template v-else>
                {{ msg.text }}<span
                  v-if="msg.streaming"
                  class="inline-block w-1 h-3.5 bg-blue-400 ml-1 align-middle animate-pulse"
                  aria-hidden="true"
                ></span>
              </template>
            </div>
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
