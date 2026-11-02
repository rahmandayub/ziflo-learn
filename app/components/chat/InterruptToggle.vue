<script setup lang="ts">
// v-model:allowInterruption — flips immediately mid-call; the recorder
// callback reads it live so Kai's audio drops on the next chunk.
import { ref } from 'vue'
import { t } from '~/utils/i18n'

const allowInterruption = defineModel<boolean>('allowInterruption', { required: true })

// One-line headphones hint, shown once per device: speaker echo is the main
// false-barge-in source, and copy is the only risk-free mitigation.
const HEADPHONES_HINT_KEY = 'ziflo.headphonesHintDismissed'
const showHeadphonesHint = ref(false)
try {
  if (typeof window === 'undefined' || window.localStorage?.getItem(HEADPHONES_HINT_KEY) !== '1') {
    showHeadphonesHint.value = true
  }
} catch {
  showHeadphonesHint.value = true
}
const dismissHeadphonesHint = () => {
  showHeadphonesHint.value = false
  try {
    window.localStorage?.setItem(HEADPHONES_HINT_KEY, '1')
  } catch {
    // Private mode: the hint simply returns next visit. Nothing breaks.
  }
}
</script>

<template>
  <div class="w-full sm:w-auto">
    <label
      for="interruptToggle"
      class="w-full sm:w-auto bg-white border border-slate-200/90 rounded-2xl px-3.5 py-1.5 flex items-center justify-between sm:justify-start space-x-3 text-xs shadow-sm cursor-pointer"
    >
    <div class="flex items-center space-x-2">
      <svg
        class="w-4 h-4 text-amber-500"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"></polygon>
      </svg>
      <div>
        <p class="font-semibold text-slate-800 leading-tight">Interrupt tutor</p>
        <p class="text-[11px] text-slate-500">Cut in while tutor is speaking</p>
      </div>
    </div>
    <span class="relative inline-flex items-center">
      <input id="interruptToggle" v-model="allowInterruption" type="checkbox" class="sr-only peer" />
      <span
        class="block w-9 h-5 bg-slate-200 peer-focus-visible:ring-2 peer-focus-visible:ring-blue-500 peer-focus-visible:ring-offset-2 rounded-full peer-checked:bg-blue-600 relative transition after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:after:translate-x-full"
        aria-hidden="true"
      ></span>
    </span>
    </label>
    <p
      v-if="showHeadphonesHint"
      class="mt-1.5 ml-1 flex items-center justify-between gap-2 text-[11px] text-slate-500"
    >
      <span>{{ t('headphones.hint') }}</span>
      <button
        type="button"
        class="shrink-0 underline underline-offset-2 hover:text-slate-700"
        :aria-label="t('headphones.dismiss')"
        @click="dismissHeadphonesHint"
      >×</button>
    </p>
  </div>
</template>
