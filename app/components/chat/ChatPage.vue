<script setup lang="ts">
import { computed } from 'vue'
import TutorHeader from './TutorHeader.vue'
import ChatStream from './ChatStream.vue'
import { useLiveSession } from '~/composables/useLiveSession'

const props = withDefaults(defineProps<{ persona?: string }>(), { persona: 'Kai' })

const { messages, status, statusMessage, isTalking, isMuted, userVolume, aiVolume, micMode } =
  useLiveSession()

// Exposed for later footer/focus tasks (Task 4/5): single volume source.
// Text mode forces 0; speaking follows aiVolume; PTT idle/muted follows 0.
const displayedVolume = computed(() => {
  if (micMode.value === 'text') return 0
  if (status.value === 'speaking') return aiVolume.value
  if (isMuted.value) return 0
  if (micMode.value === 'push_to_talk' && !isTalking.value) return 0
  return userVolume.value
})

defineExpose({ displayedVolume })
</script>

<template>
  <main class="w-full max-w-4xl mx-auto flex-1 flex flex-col overflow-hidden px-4 pt-3 pb-0">
    <TutorHeader :status="status" :status-message="statusMessage" :persona="props.persona" />
    <ChatStream :messages="messages" />
    <!-- Footer slot for Task 4 -->
    <div></div>
  </main>
</template>
