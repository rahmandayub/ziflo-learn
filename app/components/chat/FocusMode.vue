<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { greetingFor, useLiveSession } from '~/composables/useLiveSession'

export interface FocusVolumes {
  user: number
  ai: number
  talking: boolean
}

const props = withDefaults(
  defineProps<{
    open: boolean
    timerSeconds: number
    focusSpeaker: string
    focusText: string
    volumes: FocusVolumes
    status: string
    persona?: string
  }>(),
  { persona: 'Maya' }
)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'press-talk'): void
  (e: 'release-talk'): void
  (e: 'start'): void
  (e: 'hang-up'): void
}>()

// Text mode disables the mic: same triple-gate as the footer mic button.
// Read from the shared session (same instance the shell passes volumes from).
const { micMode, talkTrigger } = useLiveSession()
const micDisabled = computed(() => micMode.value === 'text')
const isTapMode = computed(() => talkTrigger.value === 'tap')

const tutorName = computed(() => (props.persona || 'Maya').trim() || 'Maya')

// Idle (no live call): show an inline Start CTA over a flat waveform line.
const showStartCta = computed(() => props.status === 'idle' || props.status === 'error')
const showHangUp = computed(
  () => props.status === 'listening' || props.status === 'speaking' || props.status === 'connecting' || props.status === 'reconnecting'
)

const formattedTimer = computed(() => {
  const s = Math.max(0, Math.floor(props.timerSeconds))
  const hrs = String(Math.floor(s / 3600)).padStart(2, '0')
  const mins = String(Math.floor((s % 3600) / 60)).padStart(2, '0')
  const secs = String(s % 60).padStart(2, '0')
  return `${hrs}:${mins}:${secs}`
})

const presenceDot = computed(() => {
  if (props.status === 'error') return 'bg-rose-400'
  if (props.status === 'idle') return 'bg-slate-400'
  if (props.status === 'connecting' || props.status === 'reconnecting') return 'bg-amber-400 animate-pulse'
  return 'bg-emerald-400 animate-pulse'
})

// Transcript mirrors the live streaming bubble; falls back to the idle
// greeting when nothing is streaming (idle / pre-greeting).
const displaySpeaker = computed(() => props.focusSpeaker || tutorName.value)
const displayText = computed(() => props.focusText || greetingFor(tutorName.value))

const canvasRef = ref<HTMLCanvasElement | null>(null)
let rafId = 0
let step = 0

const LAYERS = [
  { color: 'rgba(56, 189, 248, 0.75)', mult: 1.0, freq: 0.015, phase: 1.0 },
  { color: 'rgba(14, 165, 233, 0.45)', mult: 0.72, freq: 0.02, phase: 1.3 },
  { color: 'rgba(99, 102, 241, 0.35)', mult: 1.18, freq: 0.01, phase: 0.8 },
]

// Amplitude from real volumes: talking → mic level, otherwise AI playback
// level (0–100 each). Silence/idle → flat 2px line, never a fake animation.
const baseAmp = () => {
  const mag = props.volumes.talking ? props.volumes.user : props.volumes.ai
  const clamped = Math.max(0, Math.min(100, mag))
  if (clamped < 2) return 2
  return 4 + (clamped / 100) * 38
}

const sizeCanvas = () => {
  const canvas = canvasRef.value
  if (!canvas || !canvas.parentElement) return false
  canvas.width = canvas.parentElement.clientWidth
  canvas.height = canvas.parentElement.clientHeight
  return canvas.width > 0 && canvas.height > 0
}

const draw = () => {
  const canvas = canvasRef.value
  if (!canvas) return
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const { width, height } = canvas
  if (width === 0 || height === 0) {
    rafId = requestAnimationFrame(draw)
    return
  }
  ctx.clearRect(0, 0, width, height)
  step += 0.04
  const amp = baseAmp()

  for (const layer of LAYERS) {
    ctx.beginPath()
    ctx.strokeStyle = layer.color
    ctx.lineWidth = 3
    ctx.shadowBlur = 15
    ctx.shadowColor = '#0284c7'
    const layerAmp = Math.max(2, amp * layer.mult)
    for (let x = 0; x < width; x++) {
      const y =
        height / 2 +
        Math.sin(x * layer.freq + step * layer.phase) * layerAmp * Math.sin((x / width) * Math.PI)
      if (x === 0) ctx.moveTo(x, y)
      else ctx.lineTo(x, y)
    }
    ctx.stroke()
  }
  rafId = requestAnimationFrame(draw)
}

const startLoop = () => {
  stopLoop()
  if (!sizeCanvas()) {
    // Parent not laid out yet (transition frame); retry next frame.
    rafId = requestAnimationFrame(() => {
      if (sizeCanvas()) draw()
      else startLoop()
    })
    return
  }
  draw()
}

const stopLoop = () => {
  if (rafId) {
    cancelAnimationFrame(rafId)
    rafId = 0
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      step = 0
      startLoop()
    } else {
      stopLoop()
    }
  }
)

const onResize = () => {
  if (props.open) startLoop()
}

if (typeof window !== 'undefined') {
  window.addEventListener('resize', onResize)
}

onUnmounted(() => {
  stopLoop()
  if (typeof window !== 'undefined') {
    window.removeEventListener('resize', onResize)
  }
  if (typeof document !== 'undefined' && props.open) document.body.style.overflow = ''
})

const onMicPointerDown = (e: PointerEvent) => {
  if (micDisabled.value) return
  e.preventDefault()
  try {
    ;(e.currentTarget as HTMLElement | null)?.setPointerCapture?.(e.pointerId)
  } catch {}
  emit('press-talk')
}

const onMicPointerEnd = () => {
  if (micDisabled.value) return
  // Tap mode: the pointerup that ends the starting tap must not stop capture.
  if (isTapMode.value) return
  emit('release-talk')
}

// Keyboard parity for the focus mic: Enter/Space press-and-hold, same as footer.
const onMicKeyDown = (e: KeyboardEvent) => {
  if (micDisabled.value) return
  if (e.code !== 'Space' && e.code !== 'Enter') return
  if (e.repeat) return
  e.preventDefault()
  emit('press-talk')
}

const onMicKeyUp = (e: KeyboardEvent) => {
  if (micDisabled.value) return
  if (e.code !== 'Space' && e.code !== 'Enter') return
  e.preventDefault()
  if (isTapMode.value) return
  emit('release-talk')
}

const micBtnRef = ref<HTMLButtonElement | null>(null)
const closeBtnRef = ref<HTMLButtonElement | null>(null)

// Autofocus close on open; keep background scroll locked while open.
watch(
  () => props.open,
  (isOpen) => {
    if (typeof document === 'undefined') return
    document.body.style.overflow = isOpen ? 'hidden' : ''
    if (isOpen) {
      nextTick(() => {
        if (showStartCta.value) return
        if (!micDisabled.value) micBtnRef.value?.focus()
        else closeBtnRef.value?.focus()
      })
    }
  }
)
</script>

<template>
  <div
    v-if="open"
    id="focusModeView"
    role="dialog"
    aria-modal="true"
    aria-label="Focus Mode"
    class="fixed inset-0 z-50 bg-[#060b17] text-white flex flex-col justify-between p-6 sm:p-10 select-none"
  >
    <!-- Ambient glowing background -->
    <div class="absolute inset-0 pointer-events-none focus-glow-orb" aria-hidden="true"></div>

    <!-- Focus Header -->
    <header class="relative z-10 flex items-center justify-between">
      <div class="flex items-center space-x-3">
        <button
          id="closeFocusModeBtn"
          ref="closeBtnRef"
          type="button"
          class="p-2.5 rounded-2xl bg-white/10 hover:bg-white/20 text-white backdrop-blur transition focus-visible:ring-2 focus-visible:ring-sky-400"
          aria-label="Exit Focus Mode"
          @click="emit('close')"
        >
          <svg
            class="w-5 h-5"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="m15 18-6-6 6-6"></path>
          </svg>
        </button>
        <div>
          <span class="text-xs tracking-wider uppercase font-semibold text-sky-400">Focus Mode</span>
          <p class="text-sm font-medium text-slate-300">{{ tutorName }} AI Tutor</p>
        </div>
      </div>

      <div class="flex items-center space-x-2">
        <button
          v-if="showHangUp"
          id="focusHangUpBtn"
          type="button"
          class="px-3 py-1.5 rounded-full bg-rose-600/90 hover:bg-rose-500 text-white text-xs font-semibold transition"
          aria-label="End call (keep history)"
          @click="emit('hang-up')"
        >
          End
        </button>
        <div
          class="px-3 py-1 bg-white/10 rounded-full text-xs font-mono text-sky-300 flex items-center space-x-2 backdrop-blur"
        >
          <span class="w-2 h-2 rounded-full" :class="presenceDot"></span>
          <span id="focusTimer">{{ formattedTimer }}</span>
        </div>
      </div>
    </header>

    <!-- Center Stage: live waveform canvas + streaming transcript -->
    <div
      class="relative z-10 flex-1 flex flex-col items-center justify-center max-w-2xl mx-auto w-full text-center space-y-6"
    >
      <div class="w-full h-44 sm:h-56 relative flex items-center justify-center">
        <canvas id="waveformCanvas" ref="canvasRef" class="w-full h-full block"></canvas>
      </div>

      <div class="space-y-2 px-4 min-h-[100px] flex flex-col items-center justify-center">
        <span
          id="focusSpeakerTag"
          class="text-xs font-semibold tracking-wider uppercase text-sky-400"
          >{{ displaySpeaker }}</span
        >
        <h2
          id="focusTranscribeText"
          class="text-xl sm:text-2xl md:text-3xl font-medium tracking-tight text-slate-100 leading-snug"
        >
          &ldquo;{{ displayText }}&rdquo;
        </h2>
      </div>

      <!-- Idle/error: inline Start CTA (Focus button is disabled in TopNav, so
           this is the only way to start a call from an already-open Focus) -->
      <button
        v-if="showStartCta"
        type="button"
        class="px-8 py-4 rounded-full bg-emerald-600 hover:bg-emerald-500 text-white font-medium text-sm flex items-center gap-3 shadow-xl shadow-emerald-900/40 hover:scale-105 active:scale-95 transition-all"
        @click="emit('start')"
      >
        <svg
          class="w-5 h-5"
          fill="none"
          stroke="currentColor"
          viewBox="0 0 24 24"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M3 5a2 2 0 012-2h3.28a1 1 0 01.948.684l1.498 4.493a1 1 0 01-.502 1.21l-2.257 1.13a11.042 11.042 0 005.516 5.516l1.13-2.257a1 1 0 011.21-.502l4.493 1.498a1 1 0 01.684.949V19a2 2 0 01-2 2h-1C9.716 21 3 14.284 3 6V5z"
          />
        </svg>
        Start Speaking Practice
      </button>
    </div>

    <!-- Focus Bottom Interaction Bar -->
    <footer class="relative z-10 flex flex-col items-center space-y-4">
      <p id="focusPttHint" class="text-xs text-slate-400">
        {{
          micDisabled
            ? 'Text mode — mic is off. Exit Focus Mode to switch modes.'
            : isTapMode
            ? 'Tap the mic (or press Space) to start, tap again to send'
            : 'Hold the mic button (or hold Space) to speak, release to send'
        }}
      </p>

      <div class="flex items-center space-x-8">
        <button
          id="focusMicBtn"
          ref="micBtnRef"
          type="button"
          class="w-20 h-20 rounded-full bg-sky-600 hover:bg-sky-500 active:scale-95 text-white flex items-center justify-center shadow-lg shadow-sky-500/50 ring-4 ring-sky-400/20 transition duration-200 select-none disabled:opacity-40 disabled:pointer-events-none focus-visible:ring-4 focus-visible:ring-sky-300"
          :class="volumes.talking ? 'bg-rose-600 ring-rose-500' : ''"
          :disabled="micDisabled"
          :aria-label="micDisabled ? 'Microphone off in text mode' : isTapMode ? 'Tap to talk' : 'Hold to talk'"
          :aria-pressed="volumes.talking"
          @pointerdown="onMicPointerDown"
          @pointerup="onMicPointerEnd"
          @pointercancel="onMicPointerEnd"
          @keydown="onMicKeyDown"
          @keyup="onMicKeyUp"
          @contextmenu.prevent
        >
          <svg
            class="w-8 h-8"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"></path>
            <path d="M19 10v2a7 7 0 0 1-14 0v-2"></path>
            <line x1="12" x2="12" y1="19" y2="22"></line>
          </svg>
        </button>
      </div>
    </footer>
  </div>
</template>
