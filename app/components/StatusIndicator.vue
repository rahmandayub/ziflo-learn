<script setup lang="ts">
import type { SessionStatus } from '~/composables/useLiveSession'

defineProps<{
  status: SessionStatus
}>()
</script>

<template>
  <div class="flex items-center gap-2 px-3 py-1.5 rounded-full text-xs font-medium transition-all"
    :class="{
      'bg-zinc-800 text-zinc-400 border border-zinc-700': status === 'idle',
      'bg-amber-950/60 text-amber-300 border border-amber-800/80 animate-pulse': status === 'connecting',
      'bg-emerald-950/60 text-emerald-300 border border-emerald-800/80': status === 'listening',
      'bg-indigo-950/60 text-indigo-300 border border-indigo-800/80 ring-2 ring-indigo-500/30': status === 'speaking',
      'bg-rose-950/60 text-rose-300 border border-rose-800/80': status === 'error',
    }"
  >
    <!-- Dot Indicator -->
    <span class="relative flex h-2 w-2">
      <span
        v-if="status === 'listening' || status === 'speaking' || status === 'connecting'"
        class="animate-ping absolute inline-flex h-full w-full rounded-full opacity-75"
        :class="{
          'bg-amber-400': status === 'connecting',
          'bg-emerald-400': status === 'listening',
          'bg-indigo-400': status === 'speaking',
        }"
      />
      <span
        class="relative inline-flex rounded-full h-2 w-2"
        :class="{
          'bg-zinc-500': status === 'idle',
          'bg-amber-400': status === 'connecting',
          'bg-emerald-400': status === 'listening',
          'bg-indigo-400': status === 'speaking',
          'bg-rose-500': status === 'error',
        }"
      />
    </span>

    <!-- Status Label -->
    <span class="capitalize">
      <template v-if="status === 'idle'">Standby</template>
      <template v-else-if="status === 'connecting'">Menghubungkan...</template>
      <template v-else-if="status === 'listening'">Kai Mendengarkan</template>
      <template v-else-if="status === 'speaking'">Kai Berbicara</template>
      <template v-else-if="status === 'error'">Error</template>
    </span>
  </div>
</template>

