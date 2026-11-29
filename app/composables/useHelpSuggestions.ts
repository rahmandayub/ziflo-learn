import { computed, onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import type { ChatMsg, ConversationState, SessionStatus, TurnSuggestions } from './useLiveSession'
import { isMetaUtterance } from '../utils/analysisValidator.ts'
// Relative + explicit extension: this module is imported directly by node:test,
// which does not resolve the Nuxt `~/` alias.
import { MAX_MANUAL_HINTS } from '../utils/correctionLimits.ts'

export interface HelpSuggestion {
  text: string
  translation_id?: string
}

// The hint budget is a product threshold: it lives with the other limits in
// correctionLimits.ts. No re-export here: import from correctionLimits
// directly to avoid duplicated export names.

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
  let base: number = LEVEL_TIMEOUTS[normLevel]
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
    1: [{ text: "Think about your daily routine and personal habits.", translation_id: "Pikirkan tentang rutinitas harian dan kebiasaan pribadimu." }],
    2: [
      { text: "I usually tend to...", translation_id: "Saya biasanya cenderung..." },
      { text: "To be honest, I think...", translation_id: "Sejujurnya, menurut saya..." },
      { text: "In my experience...", translation_id: "Dari pengalaman saya..." }
    ],
    3: [
      { text: "I'd definitely say I'm more of a morning person these days.", translation_id: "Saya pasti mengatakan saya lebih suka pagi hari akhir-akhir ini." },
      { text: "It really depends on my work schedule throughout the week.", translation_id: "Itu sangat tergantung pada jadwal kerja saya sepanjang minggu." }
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
  status: Ref<SessionStatus | string>
  conversationState: Ref<ConversationState | string>
  userLevel: Ref<string>
  topic?: Ref<string>
  messages: Ref<ChatMsg[]>
  turnSuggestions?: Ref<TurnSuggestions | null | undefined>
  isMuted: Ref<boolean>
  isTalking: Ref<boolean>
}) {
  const { status, conversationState, userLevel, topic, messages, turnSuggestions, isMuted, isTalking } = options

  const currentStage = ref<1 | 2 | 3>(1)
  const currentSuggestions = ref<HelpSuggestion[]>([])
  const isHelpVisible = ref(false)
  const isRequesting = ref(false)
  const tryWithoutHelp = ref(false)
  const activeSuggestionToRead = ref<string | null>(null)
  const activeSuggestionTranslation = ref<string | null>(null)
  const showIndonesian = ref(false)
  const hasUsedHelpThisTurn = ref(false)
  // Whether this turn has reached its hint window. The manual Hint entry does
  // not exist before the first hint is offered: nobody should be able to ask
  // for help with a question Kai has not finished asking.
  const hintWindowOpen = ref(false)

  // Latency adaptivity
  const latencySamples = ref<number[]>([])
  let listeningStartedAt: number | null = null

  // Timer reference
  let timerId: ReturnType<typeof setTimeout> | null = null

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

  const resetForNewQuestion = () => {
    clearTimer()
    currentStage.value = 1
    currentSuggestions.value = []
    isHelpVisible.value = false
    activeSuggestionToRead.value = null
    activeSuggestionTranslation.value = null
    hasUsedHelpThisTurn.value = false
    hintWindowOpen.value = false
  }

  const loadSuggestionsForStage = (stage: 1 | 2 | 3) => {
    currentStage.value = stage
    const levelKey = (userLevel.value in LEVEL_TIMEOUTS ? userLevel.value : 'Intermediate') as keyof typeof LEVEL_TIMEOUTS

    let items: HelpSuggestion[] | undefined
    const liveSugg = turnSuggestions?.value
    if (liveSugg) {
      if (stage === 1 && Array.isArray(liveSugg.stage_1) && liveSugg.stage_1.length > 0) {
        items = liveSugg.stage_1
      } else if (stage === 2 && Array.isArray(liveSugg.stage_2) && liveSugg.stage_2.length > 0) {
        items = liveSugg.stage_2
      } else if (stage === 3 && Array.isArray(liveSugg.stage_3) && liveSugg.stage_3.length > 0) {
        items = liveSugg.stage_3
      }
    }

    if (!items || items.length === 0) {
      items =
        FALLBACK_SUGGESTIONS[levelKey]?.[stage] ??
        FALLBACK_SUGGESTIONS['Intermediate']?.[stage] ??
        []
    }

    currentSuggestions.value = items ?? []
    // Producing a hint is what opens the turn's hint window: from here on the
    // learner may also ask for one by hand.
    hintWindowOpen.value = true
    isHelpVisible.value = true
  }

  const advanceStage = () => {
    if (currentStage.value < 3) {
      loadSuggestionsForStage((currentStage.value + 1) as 1 | 2 | 3)
    }
  }

  // Hint budget (P3.14): asking for help is a real request and is worth
  // bounding, but the automatic timer suggestions are not counted — they arrive
  // unasked and should never be "used up".
  const hintsRemaining = ref(MAX_MANUAL_HINTS)
  const hintsExhausted = computed(() => hintsRemaining.value <= 0)

  // A call starts from `connecting` with a cleared transcript. The previous
  // session's hint and its budget must not survive that: a stale hint would
  // show up with the new call's first message, before any timer has run.
  const resetForNewSession = () => {
    resetForNewQuestion()
    hintsRemaining.value = MAX_MANUAL_HINTS
  }

  const triggerImmediately = () => {
    clearTimer()
    loadSuggestionsForStage(currentStage.value)
  }

  const triggerHelpManually = () => {
    if (hintsExhausted.value) return
    hintsRemaining.value -= 1
    triggerImmediately()
  }

  const selectSuggestionToRead = (s: HelpSuggestion) => {
    activeSuggestionToRead.value = s.text
    activeSuggestionTranslation.value = s.translation_id || null
    hasUsedHelpThisTurn.value = true
  }

  const dismissHelp = () => {
    isHelpVisible.value = false
    activeSuggestionToRead.value = null
    activeSuggestionTranslation.value = null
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
          loadSuggestionsForStage(1)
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

  // Watch voice activity: reset timer immediately
  watch(isTalking, (talking) => {
    if (talking) {
      clearTimer()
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
    } else if (conversationState.value === 'listening') {
      armTimer()
    }
  })

  // Reset when question advances (new Kai turn completes), and drop everything
  // when the transcript is cleared: the next call must not inherit this hint.
  watch(currentQuestion, (newQ, oldQ) => {
    if (!newQ) {
      if (oldQ) resetForNewSession()
      return
    }
    if (newQ !== oldQ) {
      resetForNewQuestion()
      if (conversationState.value === 'listening') {
        armTimer()
      }
    }
  })

  // Every call — fresh or reconnect — passes through `connecting`. Clearing the
  // hint there is what keeps it from appearing before the new call's timer.
  watch(status, (state) => {
    if (state === 'connecting') resetForNewSession()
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
  })

  return {
    currentStage,
    currentSuggestions,
    isHelpVisible,
    hintWindowOpen,
    isRequesting,
    tryWithoutHelp,
    activeSuggestionToRead,
    activeSuggestionTranslation,
    showIndonesian,
    hasUsedHelpThisTurn,
    hintsRemaining,
    hintsExhausted,
    averageLatency,
    triggerHelpManually,
    advanceStage,
    selectSuggestionToRead,
    dismissHelp,
    toggleTryWithoutHelp,
    playSuggestionAudio,
  }
}
