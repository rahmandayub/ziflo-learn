<script setup lang="ts">
// v-model:allowInterruption — flips immediately mid-call; the recorder
// callback reads it live so Kai's audio drops on the next chunk.
const allowInterruption = defineModel<boolean>('allowInterruption', { required: true })
</script>

<template>
  <div
    class="w-full sm:w-auto bg-white border border-slate-200/90 rounded-2xl px-3.5 py-1.5 flex items-center justify-between sm:justify-start space-x-3 text-xs shadow-sm"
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
        <p class="font-semibold text-slate-800 leading-tight">Interrupt Kai</p>
        <p class="text-[10px] text-slate-400">Cut in while tutor is speaking</p>
      </div>
    </div>
    <label class="relative inline-flex items-center cursor-pointer">
      <input id="interruptToggle" v-model="allowInterruption" type="checkbox" class="sr-only peer" />
      <div
        class="w-9 h-5 bg-slate-200 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-slate-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:bg-blue-600"
      ></div>
    </label>
  </div>
</template>
