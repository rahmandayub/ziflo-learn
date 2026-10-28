<script setup lang="ts">
import type { MicMode } from '~/composables/useLiveSession'

const props = defineProps<{
  isTalking: boolean
  micMode: MicMode
}>()
</script>

<template>
  <!-- PTT hint pill: visible only in push-to-talk mode -->
  <div
    v-if="props.micMode === 'push_to_talk'"
    id="pttHintCard"
    class="relative overflow-hidden bg-gradient-to-r from-white via-sky-50/40 to-white border border-slate-200/90 rounded-2xl px-4 py-2 flex items-center justify-between text-xs shadow-sm transition-all duration-200"
    :class="props.isTalking ? 'border-rose-300 bg-rose-50/20' : ''"
  >
    <!-- Left: keycap hint (desktop) / touch hint (mobile) -->
    <div class="flex items-center space-x-3">
      <!-- Non-interactive 3D Spacebar Keycap for Desktop (PTT is Space key, not click) -->
      <div class="hidden md:flex items-center space-x-2.5">
        <div class="relative">
          <kbd
            id="spaceKeycap"
            class="keycap-3d inline-flex items-center space-x-1.5 px-3 py-1.5 rounded-lg border border-slate-300/80 font-mono text-[11px] font-bold text-slate-700 select-none"
            :class="props.isTalking ? 'keycap-pressed' : ''"
            aria-hidden="true"
          >
            <!-- Key glyph -->
            <svg
              class="w-3.5 h-3.5 text-slate-500"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
              stroke-linecap="round"
            >
              <path d="M4 14v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"></path>
            </svg>
            <span class="tracking-wider">SPACE</span>
          </kbd>
        </div>
        <span class="text-slate-600 font-medium">Hold to speak, release to send</span>
      </div>

      <!-- Touch Hint for Mobile Screen -->
      <div class="flex md:hidden items-center space-x-2.5">
        <span class="relative flex h-2.5 w-2.5">
          <span class="animate-ping absolute inline-flex h-full w-full rounded-full bg-sky-400 opacity-75"></span>
          <span class="relative inline-flex rounded-full h-2.5 w-2.5 bg-sky-500"></span>
        </span>
        <span class="text-slate-600 font-medium">Press and hold mic to speak</span>
      </div>
    </div>

    <!-- Right: idle badge vs live recording badge -->
    <div class="flex items-center space-x-2">
      <!-- Idle hint badge -->
      <div
        v-if="!props.isTalking"
        id="pttIdleBadge"
        class="flex items-center space-x-1.5 text-slate-500"
      >
        <svg
          class="w-3.5 h-3.5 text-slate-500"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
          <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
        </svg>
        <span class="text-[11px] font-semibold tracking-wide uppercase">Voice Ready</span>
      </div>

      <!-- Active recording pulse badge with mini live bars -->
      <div
        v-else
        id="recordingBadge"
        class="flex items-center space-x-2 text-rose-600 font-semibold bg-rose-50 px-2.5 py-1 rounded-xl border border-rose-200/80"
      >
        <span class="relative flex h-2 w-2">
          <span class="animate-ping absolute inline-flex h-full w-full rounded-full bg-rose-400 opacity-75"></span>
          <span class="relative inline-flex rounded-full h-2 w-2 bg-rose-600"></span>
        </span>
        <span class="text-[11px] tracking-wide uppercase">Listening</span>
        <div class="flex items-center space-x-0.5 h-3 pl-1">
          <span class="w-0.5 bg-rose-500 rounded-full audio-bar"></span>
          <span class="w-0.5 bg-rose-500 rounded-full audio-bar"></span>
          <span class="w-0.5 bg-rose-500 rounded-full audio-bar"></span>
        </div>
      </div>
    </div>
  </div>
</template>
