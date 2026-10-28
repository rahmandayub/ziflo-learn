import { ref, computed, watch } from 'vue'
import { useAudioRecorder } from './useAudioRecorder'
import { useAudioPlayer } from './useAudioPlayer'

export type SessionStatus = 'idle' | 'connecting' | 'listening' | 'speaking' | 'error'

export function useLiveSession() {
  const status = ref<SessionStatus>('idle')
  const statusMessage = ref('')
  const errorMessage = ref('')
  const transcript = ref('')
  const targetLanguage = ref('English')
  const userLevel = ref('Intermediate')
  const micMode = ref<'open_mic' | 'push_to_talk'>('push_to_talk')
  const isTalking = ref(false) // For Push-to-Talk
  const noiseThreshold = ref(0.01) // Gate to filter background music/hum (tune: see console rms logs)
  const allowInterruption = ref(true) // Toggle: can user barge-in while Kai speaks?

  const recorder = useAudioRecorder()
  const player = useAudioPlayer()

  let ws: WebSocket | null = null
  let pttChunkCount = 0
  let droppedChunkCount = 0
  // Open-mic auto turn-end state (mirrors PTT release logic)
  let openSentCount = 0
  let openGatedCount = 0
  let openTurnActive = false
  let openLastVoiceAt = 0
  let openLastLogAt = 0
  // Barge-in debounce: require N consecutive loud chunks to trigger,
  // avoiding false triggers from speaker echo / transient noise.
  let interruptStreak = 0
  let interruptedThisTurn = false
  const INTERRUPT_MULT = 1.5
  const INTERRUPT_STREAK_NEEDED = 2 // ~160ms of loud voice

  // Max transcript chars kept for live subtitle (prevents unbounded growth).
  const MAX_TRANSCRIPT_CHARS = 500
  let lastSpeaker = ''
  const appendTranscript = (speaker: string, text: string) => {
    if (!text) return
    // Attribute turns: prefix speaker on change so user/AI text never intermix silently.
    // Backend sends speaker='kai' | 'user'; fall back to raw text for legacy messages.
    let chunk = text
    if (speaker && speaker !== lastSpeaker) {
      const label = speaker === 'user' ? 'You: ' : speaker === 'kai' ? 'Kai: ' : ''
      chunk = (transcript.value ? ' ' : '') + label + text
      lastSpeaker = speaker
    } else {
      chunk = (transcript.value && !transcript.value.endsWith(' ') ? ' ' : '') + text
    }
    let combined = transcript.value + chunk
    if (combined.length > MAX_TRANSCRIPT_CHARS) {
      // Truncate on word boundary to avoid cutting mid-word.
      let cut = combined.slice(-MAX_TRANSCRIPT_CHARS)
      const firstSpace = cut.indexOf(' ')
      if (firstSpace > 0 && firstSpace < 50) cut = cut.slice(firstSpace + 1)
      combined = cut
    }
    transcript.value = combined
  }
  const resetTranscript = () => {
    transcript.value = ''
    lastSpeaker = ''
  }

  // Shared turn-end: trailing silence + audioStreamEnd. Must allocate a fresh
  // buffer per send — reusing the same ArrayBuffer across ws.send() is unreliable.
  const sendTurnEnd = (reason: string) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return
    // 3 separate 80ms silence chunks (1280 Int16 samples each).
    for (let i = 0; i < 3; i++) {
      ws.send(new Int16Array(1280).buffer as ArrayBuffer)
    }
    ws.send(JSON.stringify({ type: 'turn_complete' }))
    console.log(`[LIVE] Turn end (${reason}): trailing silence + turn_complete`)
    resetInterruptState()
  }

  // Returns true if this chunk should be treated as a barge-in.
  // On first trigger it stops local playback immediately for
  // zero-latency feel (backend + Gemini `interrupted` event follows).
  // Streak is required on every trigger to avoid transient-noise storms.
  const tryBargeIn = (rms: number, thresh: number, source: string): boolean => {
    if (!player.isPlaying.value) {
      interruptStreak = 0
      return false
    }
    if (!allowInterruption.value) return false
    if (rms < thresh * INTERRUPT_MULT) {
      interruptStreak = 0
      return false
    }
    interruptStreak++
    if (interruptStreak < INTERRUPT_STREAK_NEEDED) {
      return false // wait for confirmation chunk
    }
    if (!interruptedThisTurn) {
      interruptedThisTurn = true
      console.log(`[LIVE][${source}] barge-in detected (rms=${rms.toFixed(4)}). Stopping local playback, streaming mic...`)
      player.stopAll()
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'interrupt', data: { source } }))
      }
    }
    return true
  }

  const resetInterruptState = () => {
    interruptStreak = 0
    interruptedThisTurn = false
  }

  // Watch isTalking for Push-to-Talk press/release
  watch(isTalking, (newVal, oldVal) => {
    if (!ws || ws.readyState !== WebSocket.OPEN) return
    if (!oldVal && newVal) {
      // PTT pressed — notify backend (diagnostic + future manual-VAD hook)
      console.log('[LIVE] PTT pressed. Sending turn_start...')
      pttChunkCount = 0
      droppedChunkCount = 0
      ws.send(JSON.stringify({ type: 'turn_start' }))
    }
    if (oldVal && !newVal) {
      // Guard: ignore mode-switch releases and empty taps so we never cut
      // Kai's turn with silence + audioStreamEnd when user said nothing.
      if (micMode.value !== 'push_to_talk') return
      if (pttChunkCount === 0) {
        console.log('[LIVE] PTT released with 0 voice chunks (blocked/empty tap) — skipping turn end')
        resetInterruptState()
        return
      }
      console.log(`[LIVE] PTT released after ~${pttChunkCount} audio chunks (${droppedChunkCount} dropped while idle). Sending trailing silence + audioStreamEnd...`)
      sendTurnEnd('ptt-release')
    }
  })

  // Reset open-mic turn state when switching modes mid-call.
  // If an open-mic turn was active, end it explicitly so Gemini does not wait
  // forever for audioStreamEnd. Suppress spurious PTT-release afterwards.
  watch(micMode, () => {
    if (openTurnActive && ws && ws.readyState === WebSocket.OPEN) {
      console.log('[LIVE] micMode switched mid-turn — ending open-mic turn explicitly')
      sendTurnEnd('mode-switch')
    }
    // Force-talk off so a held PTT button cannot fire a stale release turn.
    isTalking.value = false
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    resetInterruptState()
    console.log(`[LIVE] micMode -> ${micMode.value}, open-mic turn state reset`)
  })

  // Server turn state stays true across inter-chunk network gaps so the
  // UI does not flicker speaking -> listening mid-response.
  let aiTurnActive = false

  const resolveWsUrl = (params: URLSearchParams): string => {
    const cfg = useRuntimeConfig()
    const configured = ((cfg.public as Record<string, unknown>).wsUrl as string | undefined)?.trim()
    if (configured) return `${configured}?${params.toString()}`
    // Deploy safety: NUXT_PUBLIC_WS_URL is baked at build time. Empty value in
    // production means split frontend/backend will silently hit the wrong host.
    try {
      // @ts-expect-error - Nuxt auto-provides import.meta.env at build
      if (typeof import.meta !== 'undefined' && import.meta.env?.PROD) {
        console.warn(
          '[LIVE] NUXT_PUBLIC_WS_URL is empty in production build. ' +
            'Falling back to same-origin /ws/live (or localhost:8080). ' +
            'Set NUXT_PUBLIC_WS_URL at build time for split deploys.'
        )
      }
    } catch {}
    if (typeof window !== 'undefined' && window.location.host && !window.location.host.startsWith('localhost')) {
      const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
      return `${proto}://${window.location.host}/ws/live?${params.toString()}`
    }
    return `ws://localhost:8080/ws/live?${params.toString()}`
  }

  // Computed state to show whether AI is currently speaking or listening.
  // aiTurnActive bridges inter-chunk gaps where the playout queue briefly drains.
  const currentStatus = computed(() => {
    if (status.value === 'idle' || status.value === 'connecting' || status.value === 'error') {
      return status.value
    }
    return player.isPlaying.value || aiTurnActive ? 'speaking' : 'listening'
  })

  const startCall = async () => {
    if (status.value !== 'idle' && status.value !== 'error') return

    isTalking.value = false
    aiTurnActive = false
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    pttChunkCount = 0
    droppedChunkCount = 0
    resetInterruptState()
    status.value = 'connecting'
    statusMessage.value = 'Memulai mikrofon & speaker...'
    errorMessage.value = ''
    resetTranscript()

    try {
      // 1. Initialize audio player context ON USER GESTURE (crucial for Chrome autoplay policy!)
      await player.initContext()

      // 2. Start audio recorder with intelligent noise gate
      await recorder.startRecording((pcmBuffer, rms) => {
        if (!ws || ws.readyState !== WebSocket.OPEN) {
          console.warn('[LIVE] dropping mic chunk: ws not open')
          return
        }

        if (micMode.value === 'push_to_talk') {
          // In push-to-talk, only send when user is holding the button
          if (isTalking.value) {
            // If Kai is speaking: respect interruption toggle + RMS debounce.
            if (player.isPlaying.value) {
              if (!allowInterruption.value) {
                droppedChunkCount++
                if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
                  console.log('[LIVE] PTT blocked: interruption OFF and Kai is speaking')
                }
                return
              }
              // Require debounced loud voice (same as open-mic) to avoid
              // false triggers on silence/noise while button is held.
              if (!tryBargeIn(rms, noiseThreshold.value, 'ptt')) {
                // Not yet confirmed as barge-in: gate until streak passes.
                // Still count as dropped for diagnostics.
                droppedChunkCount++
                return
              }
            }
            pttChunkCount++
            if (pttChunkCount <= 3 || pttChunkCount % 25 === 1) {
              console.log(`[LIVE] PTT chunk #${pttChunkCount} (${pcmBuffer.byteLength} bytes, rms=${rms.toFixed(4)}) -> ws`)
            }
            ws.send(pcmBuffer)
          } else {
            droppedChunkCount++
            if (droppedChunkCount <= 2 || droppedChunkCount % 100 === 0) {
              console.log(`[LIVE] mic chunk gated (PTT not held, ${droppedChunkCount} dropped so far)`)
            }
          }
          return
        }

        // Open-mic mode: stream continuously so Gemini VAD sees
        // speech + silence context. Gate only drops leading silence;
        // once speech starts we keep streaming a short trailing tail,
        // then auto-send turn_complete after ~1.2s of silence
        // (same as PTT release: trailing silence + audioStreamEnd).
        const now = Date.now()
        const thresh = noiseThreshold.value

        // While Kai speaks: only barge-in audio passes (if toggle ON).
        if (player.isPlaying.value) {
          if (!allowInterruption.value) {
            openGatedCount++
            if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
              console.log('[LIVE][open-mic] gated: Kai speaking + interruption OFF')
            }
            return
          }
          if (tryBargeIn(rms, thresh, 'open-mic')) {
            openSentCount++
            openTurnActive = true
            openLastVoiceAt = now
            if (openSentCount <= 3 || Date.now() - openLastLogAt > 3000) {
              openLastLogAt = Date.now()
              console.log(`[LIVE][open-mic] chunk #${openSentCount} (${pcmBuffer.byteLength}B, rms=${rms.toFixed(4)}) -> ws [interrupting]`)
            }
            ws.send(pcmBuffer)
            return
          }
          // Not loud enough to barge in -> treat as background.
          openGatedCount++
          if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
            console.log(`[LIVE][open-mic] gated (Kai speaking, rms=${rms.toFixed(4)} < ${(thresh * INTERRUPT_MULT).toFixed(4)})`)
          }
          return
        }

        // Kai is listening: normal voice gate.
        if (rms >= thresh) {
          openSentCount++
          openTurnActive = true
          openLastVoiceAt = now
          if (openSentCount <= 3 || Date.now() - openLastLogAt > 3000) {
            openLastLogAt = Date.now()
            console.log(`[LIVE][open-mic] chunk #${openSentCount} (${pcmBuffer.byteLength}B, rms=${rms.toFixed(4)}, thresh=${thresh}) -> ws`)
          }
          ws.send(pcmBuffer)
          return
        }

        // Below threshold: if mid-turn, keep streaming the full trailing
        // tail until turn end so Gemini VAD gets proper end-of-speech context.
        if (openTurnActive && now - openLastVoiceAt < 1200) {
          openSentCount++
          ws.send(pcmBuffer)
          return
        }

        // Prolonged silence after speech -> auto end turn (like PTT release).
        if (openTurnActive && now - openLastVoiceAt >= 1200) {
          console.log(`[LIVE][open-mic] silence 1.2s after ${openSentCount} chunks. Sending trailing silence + turn_complete...`)
          sendTurnEnd('open-mic-silence')
          openTurnActive = false
          openSentCount = 0
          openGatedCount = 0
          return
        }

        // Pure silence / background: gate it, log sparingly.
        openGatedCount++
        if (openGatedCount <= 2 || openGatedCount % 200 === 0) {
          console.log(`[LIVE][open-mic] gated silence (rms=${rms.toFixed(4)} < ${thresh}, ${openGatedCount} gated)`)
        }
      })

      // 3. Connect WebSocket to Go backend with target language & level query params
      const params = new URLSearchParams({
        lang: targetLanguage.value,
        level: userLevel.value,
      })
      const wsUrl = resolveWsUrl(params)
      console.log(`[LIVE] Connecting to ${wsUrl}`)
      ws = new WebSocket(wsUrl)
      ws.binaryType = 'arraybuffer'

      // Shared fatal-error path: stop mic/speaker, close socket, surface error.
      // Prevents leaked recording and quota burn on half-dead backends.
      const cleanupMedia = () => {
        try {
          recorder.stopRecording()
        } catch {}
        try {
          player.stopAll()
        } catch {}
        aiTurnActive = false
        openTurnActive = false
        openSentCount = 0
        openGatedCount = 0
        pttChunkCount = 0
        droppedChunkCount = 0
        resetInterruptState()
      }
      const handleFatalError = (message: string) => {
        cleanupMedia()
        isTalking.value = false
        if (ws) {
          const sock = ws
          ws = null
          try {
            sock.close()
          } catch {}
        }
        status.value = 'error'
        statusMessage.value = ''
        errorMessage.value = message
      }

      ws.onopen = () => {
        console.log('[LIVE] WebSocket connected to Go server')
        statusMessage.value = 'Tersambung ke server, menyiapkan Kai...'
      }

      ws.onmessage = (event) => {
        try {
          const msg = JSON.parse(event.data)

          switch (msg.type) {
            case 'status':
              if (msg.status === 'listening') {
                status.value = 'listening'
                statusMessage.value = msg.message || 'Kai mendengarkan...'
              } else if (msg.status === 'connecting') {
                status.value = 'connecting'
                statusMessage.value = msg.message || 'Menghubungkan ke Gemini Live...'
              } else if (msg.status === 'reconnecting') {
                // Resume transparan: server me-reset koneksi Gemini (~10 mnt).
                // Pertahankan mic/speaker tetap jalan, jangan lempar error.
                // Tahan status logis terakhir agar orb tidak flicker ke idle.
                if (status.value !== 'listening' && status.value !== 'error') {
                  status.value = 'connecting'
                }
                statusMessage.value = msg.message || 'Menyambung ulang ke Kai...'
                console.log('[LIVE] Gemini reconnecting (context preserved):', statusMessage.value)
              }
              break

            case 'audio':
              if (msg.data) {
                // New AI turn: allow future barge-in again.
                if (!aiTurnActive) {
                  aiTurnActive = true
                  interruptedThisTurn = false
                  interruptStreak = 0
                }
                player.playChunk(msg.data)
              }
              break

            case 'transcript':
              if (msg.message) {
                appendTranscript(typeof msg.speaker === 'string' ? msg.speaker : '', msg.message)
              }
              break

            case 'interrupted':
              console.log('[LIVE] AI was interrupted (server confirmed), stopping playback')
              player.stopAll()
              aiTurnActive = false
              // Keep interruptedThisTurn=true until next AI audio chunk so a
              // single transient cannot re-trigger an interrupt storm.
              interruptStreak = 0
              break

            case 'turn_complete':
              console.log('[LIVE] AI turn complete')
              aiTurnActive = false
              resetInterruptState()
              break

            case 'error':
              console.error('[LIVE] Server error:', msg.message)
              handleFatalError(msg.message || 'Terjadi kesalahan pada server')
              break
          }
        } catch (err) {
          console.error('[LIVE] Error parsing server message:', err)
        }
      }

      ws.onerror = (err) => {
        console.error('[LIVE] WebSocket error:', err)
        handleFatalError('Gagal terhubung ke backend Go. Periksa NUXT_PUBLIC_WS_URL.')
      }

      ws.onclose = () => {
        console.log('[LIVE] WebSocket connection closed')
        // Always release media and clear socket, even when status is already
        // 'error' (e.g. backend-initiated close after Gemini error). Branch only
        // the user-visible status transition.
        const prev = status.value
        const sockWasOurs = ws !== null
        cleanupMedia()
        ws = null
        isTalking.value = false
        if (prev === 'idle') return
        if (prev === 'error') return
        // Internal status is only idle/connecting/listening/error ('speaking'
        // exists solely on derived currentStatus), so check the real states.
        const wasActive = prev === 'connecting' || prev === 'listening'
        if (wasActive || sockWasOurs) {
          // Unexpected drop (not user hangup via endCall which nulls ws first).
          if (prev !== 'idle') {
            status.value = 'error'
            statusMessage.value = ''
            if (!errorMessage.value) {
              errorMessage.value = 'Koneksi ke server terputus. Silakan mulai ulang panggilan.'
            }
          }
        } else {
          status.value = 'idle'
          statusMessage.value = 'Panggilan selesai'
        }
      }
    } catch (err: any) {
      const msg = err?.message || 'Gagal mengakses mikrofon atau audio'
      aiTurnActive = false
      openTurnActive = false
      recorder.stopRecording()
      player.stopAll()
      player.close()
      if (ws) {
        try { ws.close() } catch (_) {}
        ws = null
      }
      isTalking.value = false
      status.value = 'error'
      statusMessage.value = ''
      errorMessage.value = msg
    }
  }

  const endCall = () => {
    isTalking.value = false
    status.value = 'idle'
    statusMessage.value = ''
    resetTranscript()
    errorMessage.value = ''
    aiTurnActive = false
    openTurnActive = false
    openSentCount = 0
    openGatedCount = 0
    pttChunkCount = 0
    droppedChunkCount = 0
    resetInterruptState()

    if (ws) {
      // Prevent onclose from overriding our intentional idle state.
      const sock = ws
      ws = null
      try { sock.close() } catch (_) {}
    }

    recorder.stopRecording()
    player.stopAll()
    player.close()
  }

  // Mute mid-turn would otherwise starve the open-mic silence timer (onChunk
  // is gated in the recorder), leaving the turn stuck active. End/cancel it.
  watch(recorder.isMuted, (muted) => {
    if (!muted || !ws || ws.readyState !== WebSocket.OPEN) return
    if (micMode.value === 'open_mic' && openTurnActive) {
      sendTurnEnd('mute-mid-turn')
      openTurnActive = false
      openSentCount = 0
      openGatedCount = 0
    }
  })

  const sendText = (text: string) => {
    if (ws && ws.readyState === WebSocket.OPEN && text.trim()) {
      ws.send(
        JSON.stringify({
          type: 'text_chunk',
          data: { text: text.trim() },
        })
      )
    }
  }

  return {
    status: currentStatus,
    statusMessage,
    errorMessage,
    transcript,
    targetLanguage,
    userLevel,
    micMode,
    isTalking,
    noiseThreshold,
    allowInterruption,
    isMuted: recorder.isMuted,
    userVolume: recorder.volume,
    aiVolume: player.aiVolume,
    startCall,
    endCall,
    sendText,
    toggleMute: recorder.toggleMute,
  }
}

