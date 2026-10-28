<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import WelcomeView from './WelcomeView.vue'
import TutorHeader from './TutorHeader.vue'
import ChatStream from './ChatStream.vue'
import PttHintCard from './PttHintCard.vue'
import InputBar from './InputBar.vue'
import ModeSwitcher from './ModeSwitcher.vue'
import InterruptToggle from './InterruptToggle.vue'
import { useLiveSession } from '~/composables/useLiveSession'

const props = withDefaults(defineProps<{ persona?: string }>(), { persona: 'Kai' })

// Task 1 names used verbatim.
const { messages, status, statusMessage, errorMessage, isTalking, isMuted, userVolume, aiVolume, micMode, allowInterruption, sendText, startCall, targetLanguage, userLevel } =
  useLiveSession()

const isInitialWelcome = computed(() => status.value === 'idle' && messages.value.length === 0)

// Single volume source for footer/focus visuals.
// Text mode forces 0; speaking follows aiVolume; PTT idle/muted follows 0.
const displayedVolume = computed(() => {
  if (micMode.value === 'text') return 0
  if (status.value === 'speaking') return aiVolume.value
  if (isMuted.value) return 0
  if (micMode.value === 'push_to_talk' && !isTalking.value) return 0
  return userVolume.value
})

// Push-to-talk press/release. Owned here so the later Focus task can
// reuse them via props/emits. Text mode never talks (store also forces
// isTalking false + gates chunks, §7.6); release is unconditional so a
// mode-switch mid-hold cannot leave isTalking stuck true. Idle/error never
// keys the mic (ws===null): footer stays visible but inert, Start CTA is
// the entry point.
const pressTalk = () => {
  if (status.value === 'idle' || status.value === 'error') return
  if (micMode.value === 'text') return
  isTalking.value = true
}

const releaseTalk = () => {
  isTalking.value = false
}

// Idle/error guard for text sends: InputBar is disabled there, this is the
// backstop so no optimistic bubble fires with ws===null.
const onSendText = (text: string) => {
  if (status.value === 'idle' || status.value === 'error') return
  sendText(text)
}

const isTypingTarget = (t: EventTarget | null) => {
  const el = t as HTMLElement | null
  if (!el || !('tagName' in el)) return false
  const tag = (el.tagName || '').toUpperCase()
  if (tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable === true) return true
  // Space on buttons/selects/links activates the control — never hijack it for PTT.
  if (tag === 'BUTTON' || tag === 'SELECT' || tag === 'A' || el.getAttribute?.('role') === 'button') return true
  return false
}

const isInteractiveFocused = () => {
  const el = document.activeElement as HTMLElement | null
  if (!el || !('tagName' in el)) return false
  const tag = (el.tagName || '').toUpperCase()
  return tag === 'BUTTON' || tag === 'SELECT' || tag === 'A' || tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable === true
}

// Mic-permission guidance: MediaDevices errors are cryptic; point users at the fix.
const isMicDenied = computed(() => {
  const m = (errorMessage.value || '').toLowerCase()
  return m.includes('denied') || m.includes('permission') || m.includes('notallowed') || m.includes('microphone')
})

// Space keydown/up: PTT only, never while typing in the input
// (Space-in-input is a no-op) so typing spaces never keys the mic.
// Also never hijacks Space on focused buttons/selects/links.
const onKeyDown = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (micMode.value !== 'push_to_talk') return
  if (isTypingTarget(e.target)) return
  if (isInteractiveFocused()) return
  if (e.repeat) return
  e.preventDefault()
  pressTalk()
}

const onKeyUp = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (!isTypingTarget(e.target)) e.preventDefault()
  releaseTalk()
}

// Global release backstop: pointer released off-button, or window blurred
// mid-hold, must never leave a stuck PTT turn.
const onGlobalRelease = () => {
  if (isTalking.value) releaseTalk()
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('pointerup', onGlobalRelease)
  window.addEventListener('mouseup', onGlobalRelease)
  window.addEventListener('blur', onGlobalRelease)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('pointerup', onGlobalRelease)
  window.removeEventListener('mouseup', onGlobalRelease)
  window.removeEventListener('blur', onGlobalRelease)
})

// Reused by the later Focus task via props/emits.
defineExpose({ displayedVolume, pressTalk, releaseTalk })
</script>

<template>
  <main class="w-full max-w-4xl mx-auto flex-1 flex flex-col overflow-hidden px-4 pt-3 pb-0">
    <!-- Initial Welcome State: zero chat UI until user starts -->
    <WelcomeView
      v-if="isInitialWelcome"
      :persona="props.persona"
      :target-language="targetLanguage"
      :user-level="userLevel"
      @start="startCall"
    />

    <!-- Active or History Chat Interface -->
    <template v-if="!isInitialWelcome">
      <TutorHeader :status="status" :status-message="statusMessage" :persona="props.persona" />
      <ChatStream :messages="messages" :persona="props.persona" :status="status" />

      <!-- Post-session: clean restart CTA when call is ended with history -->
      <div v-if="status === 'idle' && messages.length > 0" class="w-full flex justify-center py-2.5">
        <button
          id="startCallBtn"
          type="button"
          class="px-6 py-2.5 rounded-full bg-emerald-600 hover:bg-emerald-500 text-white font-medium text-xs sm:text-sm flex items-center gap-2 shadow-md shadow-emerald-900/20 hover:scale-105 active:scale-95 transition-all cursor-pointer"
          @click="startCall"
        >
          <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 5a2 2 0 012-2h3.28a1 1 0 01.948.684l1.498 4.493a1 1 0 01-.502 1.21l-2.257 1.13a11.042 11.042 0 005.516 5.516l1.13-2.257a1 1 0 011.21-.502l4.493 1.498a1 1 0 01.684.949V19a2 2 0 01-2 2h-1C9.716 21 3 14.284 3 6V5z" />
          </svg>
          Start New Practice
        </button>
      </div>

      <div
        v-else-if="status === 'error'"
        class="w-full flex flex-col items-center gap-3 py-3"
      >
        <div
          class="w-full p-4 rounded-xl bg-rose-50 border border-rose-200 text-rose-700 text-xs flex items-start gap-2.5"
          role="alert"
        >
          <svg class="w-4 h-4 mt-0.5 shrink-0" fill="currentColor" viewBox="0 0 20 20">
            <path fill-rule="evenodd" d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-7 4a1 1 0 11-2 0 1 1 0 012 0zm-1-9a1 1 0 00-1 1v4a1 1 0 102 0V6a1 1 0 00-1-1z" clip-rule="evenodd" />
          </svg>
          <div class="leading-relaxed">
            <p class="font-semibold mb-0.5">Connection Failed</p>
            <p>{{ errorMessage || 'Something went wrong starting the call.' }}</p>
            <p v-if="isMicDenied" class="mt-1.5 text-rose-600">
              Microphone access was blocked. Allow mic access in your browser's site settings, then try again.
            </p>
          </div>
        </div>
        <button
          id="retryCallBtn"
          type="button"
          class="px-6 py-3 rounded-full bg-emerald-600 hover:bg-emerald-500 text-white font-medium text-sm flex items-center gap-2 shadow-xl shadow-emerald-900/40 hover:scale-105 active:scale-95 transition-all"
          @click="startCall"
        >
          Try Again
        </button>
      </div>

      <!-- Sticky footer: mode hint + input bar + mode/interrupt row -->
      <footer class="w-full shrink-0 bg-gradient-to-t from-[#f0f4f9] via-[#f0f4f9]/95 to-[#f0f4f9]/0 pt-2 pb-4">
        <div class="space-y-2.5">
          <PttHintCard :is-talking="isTalking" :mic-mode="micMode" />
          <!-- Non-PTT guidance so open-mic / text modes are not silent -->
          <div
            v-if="micMode === 'open_mic'"
            class="bg-white border border-slate-200/90 rounded-2xl px-4 py-2 flex items-center justify-between text-xs shadow-sm"
          >
            <span class="text-slate-600 font-medium">Listening continuously… just speak!</span>
            <span class="text-[11px] font-semibold tracking-wide uppercase text-emerald-600">Open mic</span>
          </div>
          <div
            v-if="micMode === 'text'"
            class="bg-white border border-slate-200/90 rounded-2xl px-4 py-2 flex items-center justify-between text-xs shadow-sm"
          >
            <span class="text-slate-600 font-medium">Text mode — mic is off, type to chat.</span>
            <span class="text-[11px] font-semibold tracking-wide uppercase text-blue-600">Text only</span>
          </div>
          <InputBar
            :mic-mode="micMode"
            :is-talking="isTalking"
            :displayed-volume="displayedVolume"
            :disabled="status === 'idle' || status === 'error'"
            @send-text="onSendText"
            @press-talk="pressTalk"
            @release-talk="releaseTalk"
          />
          <div class="flex flex-col sm:flex-row items-center justify-between gap-2.5">
            <ModeSwitcher v-model:micMode="micMode" />
            <InterruptToggle v-model:allowInterruption="allowInterruption" />
          </div>
        </div>
      </footer>
    </template>
  </main>
</template>
