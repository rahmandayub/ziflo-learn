import { computed, type Ref } from 'vue'
import type { ConversationState, SessionStatus } from './useLiveSession'

export type ScreenState = 'idle' | 'recording' | 'processing' | 'speaking' | 'feedback'

export function getScreenState(
  conversationState: ConversationState | string | undefined,
  status: SessionStatus | string | undefined,
  isTalking: boolean
): ScreenState {
  // Recording takes precedence: user is actively holding/speaking.
  if (isTalking) {
    if (
      conversationState === 'listening' ||
      conversationState === 'ai_speaking' ||
      conversationState === 'thinking' ||
      status === 'listening' ||
      status === 'speaking'
    ) {
      return 'recording'
    }
    // Talking while idle/error/connecting is inert — stay idle.
    if (
      conversationState === 'idle' ||
      conversationState === 'error' ||
      conversationState === 'connecting' ||
      conversationState === 'reconnecting'
    ) {
      return 'idle'
    }
    return 'recording'
  }
  if (conversationState === 'thinking') return 'processing'
  if (conversationState === 'ai_speaking') return 'speaking'
  // Backend `listening` means the session is open and waiting for the user,
  // NOT that the mic is capturing. Only isTalking (above) is recording.
  // Map waiting-for-user to idle so the header reads Ready (gray).
  if (conversationState === 'listening') return 'idle'
  // Fall back to raw status for transitional states.
  if (status === 'speaking') return 'speaking'
  if (status === 'listening') return 'idle'
  return 'idle'
}

export function getStatusMeta(
  screenState: ScreenState,
  character = 'Tutor',
  rawState?: string
): { label: string; dot: string } {
  switch (screenState) {
    case 'recording':
      return { label: 'Listening…', dot: 'bg-rose-600 animate-pulse' }
    case 'processing':
      return { label: 'Thinking…', dot: 'bg-amber-500 animate-pulse' }
    case 'speaking':
      return { label: `${character} is speaking…`, dot: 'bg-sky-500 animate-pulse' }
    case 'feedback':
      // Legacy alias of idle: waiting-for-user also reads Ready, never Listening….
      // Only `recording` may label Listening….
      return { label: 'Ready', dot: 'bg-ink-muted' }
    case 'idle':
    default:
      if (rawState === 'connecting') return { label: 'Connecting…', dot: 'bg-amber-400 animate-pulse' }
      if (rawState === 'reconnecting') return { label: 'Reconnecting…', dot: 'bg-amber-400 animate-pulse' }
      if (rawState === 'error') return { label: 'Error', dot: 'bg-rose-600' }
      if (rawState === 'muted') return { label: 'Muted', dot: 'bg-ink-muted' }
      return { label: 'Ready', dot: 'bg-ink-muted' }
  }
}

export function useScreenState(options: {
  status: Ref<SessionStatus | string | undefined>
  conversationState: Ref<ConversationState | string | undefined>
  isTalking: Ref<boolean | undefined>
  persona?: Ref<string | undefined> | string | undefined
}) {
  const { status, conversationState, isTalking } = options
  const personaRef = computed(() =>
    typeof options.persona === 'string' ? options.persona : (options.persona?.value ?? 'Tutor')
  )
  const screenState = computed<ScreenState>(() =>
    getScreenState(conversationState.value, status.value, isTalking.value ?? false)
  )
  const isRecording = computed(() => screenState.value === 'recording')
  const statusLabel = computed(() => getStatusMeta(screenState.value, personaRef.value, conversationState.value).label)
  const statusDotClass = computed(() => getStatusMeta(screenState.value, personaRef.value, conversationState.value).dot)
  return { screenState, isRecording, statusLabel, statusDotClass }
}
