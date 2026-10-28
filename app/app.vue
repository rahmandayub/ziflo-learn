<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import TopNav from '~/components/chat/TopNav.vue'
import TutorHeader from '~/components/chat/TutorHeader.vue'
import SettingsPopover from '~/components/chat/SettingsPopover.vue'
import { useLiveSession } from '~/composables/useLiveSession'

const { status, statusMessage, targetLanguage, userLevel, noiseThreshold, micMode } =
  useLiveSession()

const showSettings = ref(false)
const showReset = ref(false)
const focusOpen = ref(false)
const persona = ref('Kai')
const voice = ref('Alloy')

const settingsDisabled = computed(
  () => status.value === 'connecting' || status.value === 'listening' || status.value === 'speaking'
)

const onShellKeydown = (e: KeyboardEvent) => {
  if (e.key === 'Escape') {
    showSettings.value = false
    showReset.value = false
    focusOpen.value = false
  }
}

onMounted(() => {
  window.addEventListener('keydown', onShellKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onShellKeydown)
})
</script>

<template>
  <div
    class="bg-[#f0f4f9] text-slate-800 h-screen h-[100dvh] flex flex-col justify-between selection:bg-blue-100 overflow-hidden"
  >
    <TopNav
      :status="status"
      @open-focus="focusOpen = true"
      @toggle-settings="showSettings = !showSettings"
      @request-reset="showReset = true"
    >
      <template #popover>
        <SettingsPopover
          v-if="showSettings"
          :disabled="settingsDisabled"
          :mic-mode="micMode"
          v-model:targetLanguage="targetLanguage"
          v-model:userLevel="userLevel"
          v-model:noiseThreshold="noiseThreshold"
          v-model:persona="persona"
          v-model:voice="voice"
          @close="showSettings = false"
        />
      </template>
    </TopNav>

    <main class="w-full max-w-4xl mx-auto flex-1 flex flex-col overflow-hidden px-4 pt-3 pb-0">
      <TutorHeader :status="status" :status-message="statusMessage" :persona="persona" />
      <!-- ChatPage placeholder for Task 3 (ChatStream) -->
      <div class="py-8 text-center text-sm text-slate-400">
        Chat placeholder — Task 3 ChatStream goes here
      </div>
    </main>

    <!-- Footer placeholder for Task 4 -->
    <div></div>

    <!-- Modals placeholder for Task 5 -->
    <div v-if="showReset"></div>
    <div v-if="focusOpen"></div>
  </div>
</template>

<style>
* {
  box-sizing: border-box;
  font-family:
    'Inter',
    -apple-system,
    BlinkMacSystemFont,
    'Segoe UI',
    Roboto,
    sans-serif;
}

/* Custom scrollbar for clean UI */
::-webkit-scrollbar {
  width: 6px;
  height: 6px;
}
::-webkit-scrollbar-track {
  background: transparent;
}
::-webkit-scrollbar-thumb {
  background: #cbd5e1;
  border-radius: 9999px;
}
::-webkit-scrollbar-thumb:hover {
  background: #94a3b8;
}

/* Soundwave bars animation */
.audio-bar {
  animation: bounceWave 1.2s ease-in-out infinite alternate;
}
.audio-bar:nth-child(1) {
  animation-delay: 0.1s;
  height: 35%;
}
.audio-bar:nth-child(2) {
  animation-delay: 0.3s;
  height: 85%;
}
.audio-bar:nth-child(3) {
  animation-delay: 0.15s;
  height: 50%;
}
.audio-bar:nth-child(4) {
  animation-delay: 0.4s;
  height: 100%;
}
.audio-bar:nth-child(5) {
  animation-delay: 0.25s;
  height: 60%;
}

@keyframes bounceWave {
  0% {
    transform: scaleY(0.3);
  }
  100% {
    transform: scaleY(1);
  }
}

/* 3D Realistic Keycap Styling with Pressed State */
.keycap-3d {
  background: linear-gradient(180deg, #ffffff 0%, #f1f5f9 100%);
  box-shadow:
    0 3px 0 #cbd5e1,
    0 4px 6px -1px rgba(0, 0, 0, 0.08);
  transition: all 0.08s ease-in-out;
}
.keycap-3d.keycap-pressed {
  transform: translateY(3px);
  box-shadow:
    0 0 0 #cbd5e1,
    0 1px 2px rgba(0, 0, 0, 0.12);
  background: linear-gradient(180deg, #e0f2fe 0%, #bae6fd 100%);
  color: #0284c7;
  border-color: #38bdf8;
}

/* Radial glow for Focus Mode */
.focus-glow-orb {
  background: radial-gradient(circle, rgba(14, 165, 233, 0.18) 0%, rgba(2, 6, 23, 0) 70%);
}

/* Gradient fade mask for smooth chat scroll under sticky footer */
.chat-scroll-mask {
  mask-image: linear-gradient(to bottom, black calc(100% - 24px), transparent 100%);
  -webkit-mask-image: linear-gradient(to bottom, black calc(100% - 24px), transparent 100%);
}
</style>
