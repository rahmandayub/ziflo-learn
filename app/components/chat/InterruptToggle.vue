<script setup lang="ts">
// v-model:allowInterruption — flips immediately mid-call; the recorder
// callback reads it live so Kai's audio drops on the next chunk.
const allowInterruption = defineModel<boolean>('allowInterruption', { required: true })
</script>

<template>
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
</template>
