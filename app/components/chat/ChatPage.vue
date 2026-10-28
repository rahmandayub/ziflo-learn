<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import TutorHeader from './TutorHeader.vue'
import ChatStream from './ChatStream.vue'
import PttHintCard from './PttHintCard.vue'
import InputBar from './InputBar.vue'
import ModeSwitcher from './ModeSwitcher.vue'
import InterruptToggle from './InterruptToggle.vue'
import { useLiveSession } from '~/composables/useLiveSession'

const props = withDefaults(defineProps<{ persona?: string }>(), { persona: 'Kai' })

// Task 1 names used verbatim.
const { messages, status, statusMessage, isTalking, isMuted, userVolume, aiVolume, micMode, allowInterruption, sendText } =
  useLiveSession()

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
// mode-switch mid-hold cannot leave isTalking stuck true.
const pressTalk = () => {
  if (micMode.value === 'text') return
  isTalking.value = true
}

const releaseTalk = () => {
  isTalking.value = false
}

const isTypingTarget = (t: EventTarget | null) => {
  const el = t as HTMLElement | null
  if (!el || !('tagName' in el)) return false
  const tag = (el.tagName || '').toUpperCase()
  return tag === 'INPUT' || tag === 'TEXTAREA' || el.isContentEditable === true
}

// Space keydown/up: PTT only, never while typing in the input
// (Space-in-input is a no-op) so typing spaces never keys the mic.
const onKeyDown = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (micMode.value !== 'push_to_talk') return
  if (isTypingTarget(e.target)) return
  if (e.repeat) return
  e.preventDefault()
  pressTalk()
}

const onKeyUp = (e: KeyboardEvent) => {
  if (e.code !== 'Space') return
  if (micMode.value !== 'push_to_talk') return
  if (isTypingTarget(e.target)) return
  e.preventDefault()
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
    <TutorHeader :status="status" :status-message="statusMessage" :persona="props.persona" />
    <ChatStream :messages="messages" />

    <!-- Sticky footer: PTT hint + input bar + mode/interrupt row -->
    <footer class="w-full shrink-0 bg-gradient-to-t from-[#f0f4f9] via-[#f0f4f9]/95 to-[#f0f4f9]/0 pt-2 pb-4">
      <div class="space-y-2.5">
        <PttHintCard :is-talking="isTalking" :mic-mode="micMode" />
        <InputBar
          :mic-mode="micMode"
          :is-talking="isTalking"
          :displayed-volume="displayedVolume"
          @send-text="sendText"
          @press-talk="pressTalk"
          @release-talk="releaseTalk"
        />
        <div class="flex flex-col sm:flex-row items-center justify-between gap-2.5">
          <ModeSwitcher v-model:micMode="micMode" />
          <InterruptToggle v-model:allowInterruption="allowInterruption" />
        </div>
      </div>
    </footer>
  </main>
</template>
