import { computed, onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import type { ChatMsg, ConversationState, SessionStatus } from './useLiveSession'
import { isMetaUtterance } from '../utils/analysisValidator.ts'

export interface HelpSuggestion {
  text: string
  translation_id?: string
}

export const LEVEL_TIMEOUTS = {
  Beginner: 7000,
  Intermediate: 11000,
  Advanced: 17000,
} as const

export const LEVEL_CONFIGS = {
  Beginner: {
    hasAudio: true,
    hasTranslation: true,
  },
  Intermediate: {
    hasAudio: false,
    hasTranslation: true,
  },
  Advanced: {
    hasAudio: false,
    hasTranslation: false,
  },
} as const

export function computeHelpTimeout(
  level: string,
  tryWithoutHelp: boolean,
  averageLatencyMs: number = 0
): number {
  const normLevel = (level in LEVEL_TIMEOUTS ? level : 'Intermediate') as keyof typeof LEVEL_TIMEOUTS
  let base = LEVEL_TIMEOUTS[normLevel]
  if (tryWithoutHelp) {
    base += 6000
  }
  if (averageLatencyMs > 0 && averageLatencyMs > base * 0.7) {
    base = Math.max(base, Math.round(averageLatencyMs * 1.25))
  }
  return base
}

const FALLBACK_SUGGESTIONS: Record<string, Record<number, HelpSuggestion[]>> = {
  Beginner: {
    1: [{ text: "Tell Kai a simple fact about yourself or your day.", translation_id: "Ceritakan pada Kai satu hal sederhana tentang dirimu atau harimu." }],
    2: [
      { text: "I usually...", translation_id: "Saya biasanya..." },
      { text: "Yesterday, I...", translation_id: "Kemarin, saya..." }
    ],
    3: [
      { text: "I usually prefer mornings because it is quiet.", translation_id: "Saya biasanya lebih suka pagi karena tenang." },
      { text: "I am a night owl because I focus better late.", translation_id: "Saya orang malam karena lebih fokus larut malam." }
    ]
  },
  Intermediate: {
    1: [{ text: "Think about your daily routine and personal habits." }],
    2: [
      { text: "I usually tend to..." },
      { text: "To be honest, I think..." },
      { text: "In my experience..." }
    ],
    3: [
      { text: "I'd definitely say I'm more of a morning person these days." },
      { text: "It really depends on my work schedule throughout the week." }
    ]
  },
  Advanced: {
    1: [{ text: "Consider contrasting perspectives or trade-offs." }],
    2: [
      { text: "Although there are valid points on both sides..." },
      { text: "From my perspective, the underlying issue revolves around..." }
    ],
    3: [
      { text: "Challenge: Try using 'Although' or 'On the other hand' to express a nuanced view." }
    ]
  }
}

export function useHelpSuggestions(options: {
  status: Ref<SessionStatus>
  conversationState: Ref<ConversationState>
  userLevel: Ref<string>
  topic?: Ref<string>
  messages: Ref<ChatMsg[]>
  isMuted: Ref<boolean>
  isTalking: Ref<boolean>
}) {
  const { status, conversationState, userLevel, topic, messages, isMuted, isTalking } = options

  const currentStage = ref<1 | 2 | 3>(1)
  const currentSuggestions = ref<HelpSuggestion[]>([])
  const isHelpVisible = ref(false)
  const isRequesting = ref(false)
  const tryWithoutHelp = ref(false)
  const activeSuggestionToRead = ref<string | null>(null)
  const showIndonesian = ref(false)
  const hasUsedHelpThisTurn = ref(false)

  // Cache per question + level + stage
  const cache = new Map<string, HelpSuggestion[]>()

  // Latency adaptivity
  const latencySamples = ref<number[]>([])
  let listeningStartedAt: number | null = null

  // Timer reference
  let timerId: ReturnType<typeof setTimeout> | null = null
  let currentAbortController: AbortController | null = null

  const averageLatency = computed(() => {
    if (latencySamples.value.length === 0) return 0
    const sum = latencySamples.value.reduce((a, b) => a + b, 0)
    return Math.round(sum / latencySamples.value.length)
  })

  const currentQuestion = computed(() => {
    for (let i = messages.value.length - 1; i >= 0; i--) {
      const m = messages.value[i]
      if (m && m.role === 'kai' && m.text && !m.streaming) {
        return m.text
      }
    }
    return ''
  })

  const clearTimer = () => {
    if (timerId !== null) {
      clearTimeout(timerId)
      timerId = null
    }
  }

  const cancelInFlight = () => {
    if (currentAbortController) {
      currentAbortController.abort()
      currentAbortController = null
    }
    isRequesting.value = false
  }

  const resetForNewQuestion = () => {
    clearTimer()
    cancelInFlight()
    currentStage.value = 1
    currentSuggestions.value = []
    isHelpVisible.value = false
    activeSuggestionToRead.value = null
    hasUsedHelpThisTurn.value = false
  }

  const fetchSuggestions = async (stage: 1 | 2 | 3) => {
    const question = currentQuestion.value
    const levelKey = (userLevel.value in LEVEL_TIMEOUTS ? userLevel.value : 'Intermediate') as keyof typeof LEVEL_TIMEOUTS
    const cacheKey = `${question}::${levelKey}::${stage}`

    if (cache.has(cacheKey)) {
      currentSuggestions.value = cache.get(cacheKey)!
      isHelpVisible.value = true
      return
    }

    cancelInFlight()
    const controller = new AbortController()
    currentAbortController = controller
    isRequesting.value = true

    try {
      const host = typeof window !== 'undefined' && window.location.hostname ? window.location.hostname : 'localhost'
      const res = await fetch(`http://${host}:8080/api/suggest-help`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          level: userLevel.value,
          stage,
          question,
          topic: topic?.value || '',
          history: messages.value.slice(-6).map((m) => ({ role: m.role, text: m.text })),
        }),
        signal: controller.signal,
      })

      if (!res.ok) throw new Error(`HTTP error ${res.status}`)
      const data = await res.json()
      if (data && Array.isArray(data.suggestions) && data.suggestions.length > 0) {
        cache.set(cacheKey, data.suggestions)
        currentSuggestions.value = data.suggestions
        isHelpVisible.value = true
      } else {
        throw new Error('Empty suggestions')
      }
    } catch (e: any) {
      if (e?.name !== 'AbortError') {
        const fallback = FALLBACK_SUGGESTIONS[levelKey]?.[stage] || FALLBACK_SUGGESTIONS.Intermediate[stage]
        currentSuggestions.value = fallback
        isHelpVisible.value = true
      }
    } finally {
      isRequesting.value = false
      currentAbortController = null
    }
  }

  const advanceStage = () => {
    if (currentStage.value < 3) {
      currentStage.value = (currentStage.value + 1) as 1 | 2 | 3
      fetchSuggestions(currentStage.value)
    }
  }

  const triggerImmediately = () => {
    clearTimer()
    fetchSuggestions(currentStage.value)
  }

  const triggerHelpManually = () => {
    triggerImmediately()
  }

  const selectSuggestionToRead = (s: HelpSuggestion) => {
    activeSuggestionToRead.value = s.text
    hasUsedHelpThisTurn.value = true
  }

  const dismissHelp = () => {
    isHelpVisible.value = false
    activeSuggestionToRead.value = null
  }

  const toggleTryWithoutHelp = () => {
    tryWithoutHelp.value = !tryWithoutHelp.value
    clearTimer()
    armTimer()
  }

  const playSuggestionAudio = (text: string) => {
    if (typeof window === 'undefined' || !window.speechSynthesis) return
    window.speechSynthesis.cancel()
    const utterance = new SpeechSynthesisUtterance(text)
    utterance.lang = 'en-US'
    utterance.rate = 0.9
    window.speechSynthesis.speak(utterance)
  }

  const armTimer = () => {
    clearTimer()
    if (conversationState.value !== 'listening' || isMuted.value || isTalking.value) {
      return
    }

    listeningStartedAt = Date.now()
    const timeout = computeHelpTimeout(userLevel.value, tryWithoutHelp.value, averageLatency.value)

    timerId = setTimeout(() => {
      timerId = null
      if (conversationState.value === 'listening' && !isTalking.value && !isMuted.value) {
        if (!isHelpVisible.value) {
          fetchSuggestions(1)
        } else if (currentStage.value < 3) {
          advanceStage()
        }
      }
    }, timeout)
  }

  // Watch conversationState
  watch(conversationState, (state, prevState) => {
    if (state === 'listening') {
      if (prevState !== 'listening') {
        armTimer()
      }
    } else {
      clearTimer()
      cancelInFlight()
      if (state === 'ai_speaking') {
        // Record latency if user just finished answering
        if (listeningStartedAt !== null) {
          const lat = Date.now() - listeningStartedAt
          if (lat > 1000 && lat < 45000) {
            latencySamples.value.push(lat)
            if (latencySamples.value.length > 10) latencySamples.value.shift()
          }
          listeningStartedAt = null
        }
      }
    }
  })

  // Watch voice activity: reset timer immediately and cancel request
  watch(isTalking, (talking) => {
    if (talking) {
      clearTimer()
      cancelInFlight()
      if (hasUsedHelpThisTurn.value) {
        // Mark latest pending user message as assisted
        const last = messages.value[messages.value.length - 1]
        if (last && last.role === 'user') {
          last.assisted = true
        }
      }
    } else {
      if (conversationState.value === 'listening') {
        armTimer()
      }
    }
  })

  // Watch muted state
  watch(isMuted, (muted) => {
    if (muted) {
      clearTimer()
      cancelInFlight()
    } else if (conversationState.value === 'listening') {
      armTimer()
    }
  })

  // Reset when question advances (new Kai turn completes)
  watch(currentQuestion, (newQ, oldQ) => {
    if (newQ && newQ !== oldQ) {
      resetForNewQuestion()
      if (conversationState.value === 'listening') {
        armTimer()
      }
    }
  })

  // Check if learner spoke a meta utterance to trigger help immediately
  watch(
    () => messages.value[messages.value.length - 1],
    (lastMsg) => {
      if (lastMsg && lastMsg.role === 'user' && isMetaUtterance(lastMsg.text)) {
        triggerImmediately()
      }
    },
    { deep: true }
  )

  onMounted(() => {
    if (conversationState.value === 'listening') {
      armTimer()
    }
  })

  onUnmounted(() => {
    clearTimer()
    cancelInFlight()
  })

  return {
    currentStage,
    currentSuggestions,
    isHelpVisible,
    isRequesting,
    tryWithoutHelp,
    activeSuggestionToRead,
    showIndonesian,
    hasUsedHelpThisTurn,
    averageLatency,
    triggerHelpManually,
    advanceStage,
    selectSuggestionToRead,
    dismissHelp,
    toggleTryWithoutHelp,
    playSuggestionAudio,
  }
}
