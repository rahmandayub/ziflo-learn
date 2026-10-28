<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useLiveSession } from '~/composables/useLiveSession'
import StatusIndicator from './StatusIndicator.vue'

const {
  status,
  statusMessage,
  errorMessage,
  transcript,
  targetLanguage,
  userLevel,
  micMode,
  isTalking,
  noiseThreshold,
  allowInterruption,
  isMuted,
  userVolume,
  aiVolume,
  startCall,
  endCall,
  sendText,
  toggleMute,
} = useLiveSession()

const inputText = ref('')

const displayedVolume = computed(() => {
  if (status.value === 'speaking') {
    return aiVolume.value
  }
  if (isMuted.value) return 0
  if (micMode.value === 'push_to_talk' && !isTalking.value) {
    return 0
  }
  return userVolume.value
})

const handleSendText = () => {
  if (inputText.value.trim()) {
    sendText(inputText.value)
    inputText.value = ''
  }
}

const onKeyDown = (e: KeyboardEvent) => {
  if (
    (e.code === 'Space' || e.key === ' ') &&
    micMode.value === 'push_to_talk' &&
    (status.value === 'listening' || status.value === 'speaking') &&
    !(e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement)
  ) {
    e.preventDefault()
    if (!isTalking.value) {
      isTalking.value = true
    }
  }
}
const onKeyUp = (e: KeyboardEvent) => {
  if ((e.code === 'Space' || e.key === ' ') && micMode.value === 'push_to_talk') {
    e.preventDefault()
    isTalking.value = false
  }
}
// Global listeners to prevent isTalking from getting stuck when releasing mouse/touch anywhere
const releaseTalk = () => {
  if (isTalking.value) {
    isTalking.value = false
  }
}

// Press-and-hold via Pointer Events (unified mouse/touch/pen).
// Separate mousedown/mouseup + touchstart/touchend handlers are prone to double-fire
// (mouse emulation after touch instantly resets isTalking), leaving the orb
// stuck gray even while the button is held.
const pressTalk = (e: PointerEvent) => {
  // Prevent button focus & scroll/zoom while holding on mobile.
  e.preventDefault()
  try {
    ;(e.currentTarget as HTMLElement | null)?.setPointerCapture?.(e.pointerId)
  } catch {}
  isTalking.value = true
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('mouseup', releaseTalk)
  window.addEventListener('touchend', releaseTalk)
  window.addEventListener('pointerup', releaseTalk)
  window.addEventListener('pointercancel', releaseTalk)
  window.addEventListener('blur', releaseTalk)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('mouseup', releaseTalk)
  window.removeEventListener('touchend', releaseTalk)
  window.removeEventListener('pointerup', releaseTalk)
  window.removeEventListener('pointercancel', releaseTalk)
  window.removeEventListener('blur', releaseTalk)
  endCall()
})

const languages = [
  { label: 'English (US)', value: 'English' },
  { label: 'Japanese (日本語)', value: 'Japanese' },
  { label: 'Spanish (Español)', value: 'Spanish' },
  { label: 'German (Deutsch)', value: 'German' },
  { label: 'French (Français)', value: 'French' },
  { label: 'Mandarin (中文)', value: 'Mandarin Chinese' },
]

const levels = [
  { label: 'Beginner (A1 - A2)', value: 'Beginner' },
  { label: 'Intermediate (B1 - B2)', value: 'Intermediate' },
  { label: 'Advanced (C1 - C2)', value: 'Advanced' },
]
</script>

<template>
  <div class="w-full max-w-xl mx-auto flex flex-col items-center">
    <!-- Header / Status Bar -->
    <div class="w-full flex items-center justify-between mb-8 pb-4 border-b border-zinc-800">
      <div class="flex items-center gap-3">
        <div class="w-9 h-9 rounded-xl bg-gradient-to-tr from-indigo-500 to-emerald-400 flex items-center justify-center font-bold text-white shadow-lg shadow-indigo-500/20">
          K
        </div>
        <div>
          <h2 class="text-sm font-semibold text-zinc-100">Kai Tutor</h2>
          <p class="text-xs text-zinc-400">Gemini Live Conversational Voice</p>
        </div>
      </div>
      <StatusIndicator :status="status" />
    </div>

    <!-- Configuration (Language, Level & Mic Mode) -->
    <div
      v-if="status === 'idle' || status === 'error'"
      class="w-full mb-8 p-5 rounded-2xl bg-zinc-900/60 border border-zinc-800/80 backdrop-blur-sm flex flex-col gap-4"
    >
      <div class="grid grid-cols-2 gap-3">
        <div>
          <label class="block text-xs font-medium text-zinc-400 mb-1.5">Target Language</label>
          <select
            v-model="targetLanguage"
            class="w-full px-3 py-2 text-sm bg-zinc-800/80 text-zinc-200 border border-zinc-700/60 rounded-xl focus:outline-none focus:ring-2 focus:ring-indigo-500 transition-all cursor-pointer"
          >
            <option v-for="lang in languages" :key="lang.value" :value="lang.value">
              {{ lang.label }}
            </option>
          </select>
        </div>

        <div>
          <label class="block text-xs font-medium text-zinc-400 mb-1.5">Proficiency Level</label>
          <select
            v-model="userLevel"
            class="w-full px-3 py-2 text-sm bg-zinc-800/80 text-zinc-200 border border-zinc-700/60 rounded-xl focus:outline-none focus:ring-2 focus:ring-indigo-500 transition-all cursor-pointer"
          >
            <option v-for="lvl in levels" :key="lvl.value" :value="lvl.value">
              {{ lvl.label }}
            </option>
          </select>
        </div>
      </div>

      <!-- Microphone Mode (Noise Prevention) -->
      <div class="pt-3 border-t border-zinc-800/80 flex items-center justify-between">
        <div>
          <label class="block text-xs font-medium text-zinc-300">Microphone Mode</label>
          <p class="text-[11px] text-zinc-500">Choose Push-to-Talk if the room has music/noise.</p>
        </div>
        <div class="flex items-center gap-2">
          <div class="flex items-center gap-1 p-1 bg-zinc-800 rounded-xl">
            <button
              @click="micMode = 'push_to_talk'"
              class="px-2.5 py-1 text-xs rounded-lg font-medium transition-all"
              :class="micMode === 'push_to_talk' ? 'bg-indigo-600 text-white shadow' : 'text-zinc-400 hover:text-zinc-200'"
            >
              Push-to-Talk
            </button>
            <button
              @click="micMode = 'open_mic'"
              class="px-2.5 py-1 text-xs rounded-lg font-medium transition-all"
              :class="micMode === 'open_mic' ? 'bg-indigo-600 text-white shadow' : 'text-zinc-400 hover:text-zinc-200'"
            >
              Open Mic
            </button>
          </div>
        </div>
      </div>

      <!-- Open-mic noise gate threshold -->
      <div v-if="micMode === 'open_mic'" class="pt-3 border-t border-zinc-800/80">
        <label class="block text-xs font-medium text-zinc-300 mb-1.5">Mic Sensitivity (Open Mic) — {{ noiseThreshold.toFixed(3) }}</label>
        <input
          v-model.number="noiseThreshold"
          type="range"
          min="0.005"
          max="0.05"
          step="0.001"
          class="w-full accent-emerald-500"
        />
        <p class="text-[11px] text-zinc-500 mt-1">Increase if music/noise leaks through, decrease if quiet voice gets cut off.</p>
      </div>

      <!-- Interruption Toggle (pre-call) -->
      <div class="pt-3 border-t border-zinc-800/80 flex items-center justify-between">
        <div>
          <label class="block text-xs font-medium text-zinc-300">Interrupt Kai</label>
          <p class="text-[11px] text-zinc-500">ON: you can interrupt while Kai speaks. OFF: Kai always finishes speaking.</p>
        </div>
        <button
          @click="allowInterruption = !allowInterruption"
          class="relative w-11 h-6 rounded-full transition-all shrink-0"
          :class="allowInterruption ? 'bg-emerald-600' : 'bg-zinc-700'"
          :title="allowInterruption ? 'Interruption on' : 'Interruption off'"
        >
          <span
            class="absolute top-0.5 w-5 h-5 rounded-full bg-white shadow transition-all"
            :class="allowInterruption ? 'left-[22px]' : 'left-0.5'"
          />
        </button>
      </div>
    </div>

    <!-- Visualizer / Interactive Voice Orb -->
    <div class="relative w-64 h-64 my-6 flex items-center justify-center">
      <!-- Outer Ripple 2 -->
      <div
        class="absolute rounded-full transition-all duration-150 ease-out"
        :class="{
          'opacity-0 scale-75': status === 'idle',
          'bg-indigo-500/10 border border-indigo-500/20': status === 'speaking',
          'bg-emerald-500/10 border border-emerald-500/20': status === 'listening' && (micMode !== 'push_to_talk' || isTalking),
          'opacity-0': status === 'listening' && micMode === 'push_to_talk' && !isTalking,
        }"
        :style="{
          width: `${160 + displayedVolume * 1.5}px`,
          height: `${160 + displayedVolume * 1.5}px`,
        }"
      />

      <!-- Outer Ripple 1 -->
      <div
        class="absolute rounded-full transition-all duration-150 ease-out"
        :class="{
          'opacity-0 scale-75': status === 'idle',
          'bg-indigo-500/20 border border-indigo-500/30': status === 'speaking',
          'bg-emerald-500/20 border border-emerald-500/30': status === 'listening' && (micMode !== 'push_to_talk' || isTalking),
          'opacity-0': status === 'listening' && micMode === 'push_to_talk' && !isTalking,
        }"
        :style="{
          width: `${130 + displayedVolume}px`,
          height: `${130 + displayedVolume}px`,
        }"
      />

      <!-- Core Glowing Orb -->
      <div
        class="relative z-10 w-32 h-32 rounded-full flex items-center justify-center shadow-2xl transition-all duration-300"
        :class="{
          'bg-zinc-800 border-2 border-zinc-700/60 shadow-black/40': status === 'idle',
          'bg-gradient-to-tr from-amber-600 to-amber-400 shadow-amber-500/30 animate-pulse': status === 'connecting',
          'bg-gradient-to-tr from-emerald-600 to-teal-400 shadow-emerald-500/30': status === 'listening' && (micMode !== 'push_to_talk' || isTalking),
          'bg-zinc-800 border-2 border-emerald-800/80 shadow-black/40': status === 'listening' && micMode === 'push_to_talk' && !isTalking,
          'bg-gradient-to-tr from-indigo-600 to-purple-500 shadow-indigo-500/40 scale-105': status === 'speaking',
          'bg-rose-900 border-2 border-rose-700 shadow-rose-900/50': status === 'error',
        }"
      >
        <!-- Icon / Wave Inside Orb -->
        <div v-if="status === 'idle'" class="text-zinc-500">
          <svg class="w-10 h-10" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8" d="M19 11a7 7 0 01-7 7m0 0a7 7 0 01-7-7m7 7v4m0 0H8m4 0h4m-4-8a3 3 0 01-3-3V5a3 3 0 116 0v6a3 3 0 01-3 3z" />
          </svg>
        </div>

        <div v-else-if="status === 'connecting'" class="text-white animate-spin">
          <svg class="w-8 h-8" fill="none" viewBox="0 0 24 24">
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
          </svg>
        </div>

        <!-- Active Wave Bars -->
        <div v-else-if="status === 'listening' || status === 'speaking'" class="flex items-center gap-1.5 h-8">
          <span
            v-for="i in 5"
            :key="i"
            class="w-1.5 bg-white rounded-full transition-all duration-75"
            :style="{
              height: `${Math.max(6, Math.min(32, displayedVolume * (0.3 + (i % 3) * 0.25)))}px`,
            }"
          />
        </div>

        <div v-else-if="status === 'error'" class="text-rose-300">
          <svg class="w-8 h-8" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
          </svg>
        </div>
      </div>
    </div>

    <!-- Status Subtitle Message -->
    <div class="h-8 flex items-center justify-center text-center mb-8">
      <p v-if="statusMessage" class="text-sm text-zinc-300 animate-fade-in font-medium">
        {{ statusMessage }}
      </p>
      <p v-else-if="status === 'idle'" class="text-sm text-zinc-500">
        Press the call button to start conversation practice.
      </p>
    </div>

    <!-- Real-time Live Subtitle / Transcript -->
    <div
      v-if="status === 'listening' || status === 'speaking' || transcript"
      class="w-full min-h-[56px] max-h-36 overflow-y-auto mb-6 p-4 rounded-2xl bg-zinc-900/90 border border-zinc-800 text-center flex items-center justify-center transition-all shadow-inner"
    >
      <p v-if="transcript" class="text-sm text-zinc-200 font-medium leading-relaxed">
        “{{ transcript }}”
      </p>
      <p v-else class="text-xs text-zinc-500 italic">
        {{ status === 'speaking' ? 'Kai is speaking...' : 'Listening to you...' }}
      </p>
    </div>

    <!-- Error Banner -->
    <div
      v-if="errorMessage"
      class="w-full mb-6 p-4 rounded-xl bg-rose-950/40 border border-rose-800/80 text-rose-300 text-xs flex items-start gap-2.5"
    >
      <svg class="w-4 h-4 mt-0.5 shrink-0" fill="currentColor" viewBox="0 0 20 20">
        <path fill-rule="evenodd" d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-7 4a1 1 0 11-2 0 1 1 0 012 0zm-1-9a1 1 0 00-1 1v4a1 1 0 102 0V6a1 1 0 00-1-1z" clip-rule="evenodd" />
      </svg>
      <div class="leading-relaxed">
        <p class="font-semibold mb-0.5">Connection Failed</p>
        <p>{{ errorMessage }}</p>
      </div>
    </div>

    <!-- Call Control Actions -->
    <div class="flex flex-col items-center gap-4 w-full">
      <!-- Mic Mode Selector (Active during call) -->
      <div v-if="status === 'listening' || status === 'speaking'" class="flex flex-col items-center gap-2 mb-1">
        <div class="flex items-center gap-2 p-1 bg-zinc-900 border border-zinc-800 rounded-xl">
          <button
            @click="micMode = 'push_to_talk'"
            class="px-3 py-1 text-xs rounded-lg font-medium transition-all"
            :class="micMode === 'push_to_talk' ? 'bg-indigo-600 text-white' : 'text-zinc-400 hover:text-zinc-200'"
          >
            Push-to-Talk (Noisy Room)
          </button>
          <button
            @click="micMode = 'open_mic'"
            class="px-3 py-1 text-xs rounded-lg font-medium transition-all"
            :class="micMode === 'open_mic' ? 'bg-indigo-600 text-white' : 'text-zinc-400 hover:text-zinc-200'"
          >
            Open Mic (Auto)
          </button>
        </div>
        <button
          @click="allowInterruption = !allowInterruption"
          class="flex items-center gap-2 px-3 py-1 text-[11px] rounded-full border transition-all"
          :class="allowInterruption ? 'bg-emerald-600/15 text-emerald-300 border-emerald-600/40' : 'bg-zinc-900 text-zinc-500 border-zinc-800'"
          :title="allowInterruption ? 'Click to disable interruption' : 'Click to enable interruption'"
        >
          <span class="w-1.5 h-1.5 rounded-full" :class="allowInterruption ? 'bg-emerald-400 animate-pulse' : 'bg-zinc-600'" />
          {{ allowInterruption ? 'Interruption ON — can interrupt Kai' : 'Interruption OFF — Kai speaks until done' }}
        </button>
      </div>

      <!-- Push to Talk Hold Button -->
      <div v-if="(status === 'listening' || status === 'speaking') && micMode === 'push_to_talk'" class="w-full max-w-xs mb-2">
        <button
          @pointerdown="pressTalk"
          @pointerup="releaseTalk"
          @pointerleave="releaseTalk"
          @pointercancel="releaseTalk"
          @contextmenu.prevent
          class="w-full py-3.5 rounded-2xl text-sm font-semibold transition-all flex items-center justify-center gap-2 shadow-lg select-none touch-none"
          style="touch-action: none; -webkit-user-select: none; user-select: none;"
          :class="isTalking ? 'bg-emerald-500 text-white ring-4 ring-emerald-500/30 scale-95' : 'bg-zinc-800 hover:bg-zinc-700 text-zinc-200'"
        >
          <span class="w-2.5 h-2.5 rounded-full" :class="isTalking ? 'bg-white animate-ping' : 'bg-zinc-500'" />
          {{ isTalking ? 'Recording... (Release to Send)' : 'Hold Space / Click to Talk' }}
        </button>
      </div>

      <!-- Action Buttons Row -->
      <div class="flex items-center gap-4">
        <!-- Mute Toggle (Only active during call) -->
        <button
          v-if="status === 'listening' || status === 'speaking'"
          @click="toggleMute"
          class="w-13 h-13 rounded-full flex items-center justify-center transition-all shadow-lg"
          :class="isMuted ? 'bg-amber-600/30 text-amber-400 border border-amber-600/80' : 'bg-zinc-800 text-zinc-300 hover:bg-zinc-700'"
          title="Mute / Unmute"
        >
          <svg v-if="!isMuted" class="w-6 h-6" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 11a7 7 0 01-7 7m0 0a7 7 0 01-7-7m7 7v4m0 0H8m4 0h4m-4-8a3 3 0 01-3-3V5a3 3 0 116 0v6a3 3 0 01-3 3z" />
          </svg>
          <svg v-else class="w-6 h-6" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5.586 15H4a1 1 0 01-1-1v-4a1 1 0 011-1h1.586l4.707-4.707C10.923 3.663 12 4.109 12 5v14c0 .891-1.077 1.337-1.707.707L5.586 15z" clip-rule="evenodd" />
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M17 14l2-2m0 0l2-2m-2 2l-2-2m2 2l2 2" />
          </svg>
        </button>

        <!-- Main Action Button (Call / Hangup) -->
        <button
          v-if="status === 'idle' || status === 'error'"
          @click="startCall"
          class="px-8 py-4 rounded-full bg-emerald-600 hover:bg-emerald-500 text-white font-medium text-sm flex items-center gap-3 shadow-xl shadow-emerald-900/40 hover:shadow-emerald-700/50 hover:scale-105 active:scale-95 transition-all"
        >
          <svg class="w-5 h-5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 5a2 2 0 012-2h3.28a1 1 0 01.948.684l1.498 4.493a1 1 0 01-.502 1.21l-2.257 1.13a11.042 11.042 0 005.516 5.516l1.13-2.257a1 1 0 011.21-.502l4.493 1.498a1 1 0 01.684.949V19a2 2 0 01-2 2h-1C9.716 21 3 14.284 3 6V5z" />
          </svg>
          Start Speaking Practice
        </button>

        <button
          v-else
          @click="endCall"
          class="px-8 py-4 rounded-full bg-rose-600 hover:bg-rose-500 text-white font-medium text-sm flex items-center gap-3 shadow-xl shadow-rose-950/50 hover:scale-105 active:scale-95 transition-all"
        >
          <svg class="w-5 h-5 rotate-135" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M3 5a2 2 0 012-2h3.28a1 1 0 01.948.684l1.498 4.493a1 1 0 01-.502 1.21l-2.257 1.13a11.042 11.042 0 005.516 5.516l1.13-2.257a1 1 0 011.21-.502l4.493 1.498a1 1 0 01.684.949V19a2 2 0 01-2 2h-1C9.716 21 3 14.284 3 6V5z" />
          </svg>
          End Call
        </button>
      </div>

      <!-- Quick Text Chat Fallback for Noisy Rooms -->
      <div v-if="status === 'listening' || status === 'speaking'" class="w-full max-w-md mt-4 flex items-center gap-2">
        <input
          v-model="inputText"
          @keydown.enter="handleSendText"
          placeholder="Type text if noisy (e.g. Hello Kai)..."
          class="flex-1 px-4 py-2 text-xs bg-zinc-900 border border-zinc-800 rounded-full text-zinc-200 focus:outline-none focus:ring-1 focus:ring-indigo-500"
        />
        <button
          @click="handleSendText"
          class="px-4 py-2 bg-indigo-600 hover:bg-indigo-500 rounded-full text-xs font-semibold text-white transition-all shrink-0"
        >
          Send
        </button>
      </div>
    </div>
  </div>
</template>

