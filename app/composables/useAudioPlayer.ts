import { ref } from 'vue'
import { debug, error } from '~/utils/logger'

export function useAudioPlayer() {
  const isPlaying = ref(false)
  const aiVolume = ref(0)

  let audioContext: AudioContext | null = null
  let analyserNode: AnalyserNode | null = null
  let nextPlayTime = 0
  let activeSources: AudioBufferSourceNode[] = []
  let animFrameId: number | null = null
  // Generation token: incremented on stopAll/close so in-flight playChunk
  // awaiting init/decode cannot resurrect audio after interrupt/hangup.
  let generation = 0

  const initContext = async () => {
    if (!audioContext || audioContext.state === 'closed') {
      // Use system default sampleRate to prevent NotSupportedError on sound hardware
      audioContext = new (window.AudioContext || (window as any).webkitAudioContext)()
      analyserNode = audioContext.createAnalyser()
      analyserNode.fftSize = 256
      analyserNode.connect(audioContext.destination)
      startVisualizer()
    }
    if (audioContext.state === 'suspended') {
      await audioContext.resume()
    }
    debug('player.context_init', { state: audioContext.state, sample_rate: audioContext.sampleRate })
  }

  let vizBuffer: Uint8Array<ArrayBuffer> | null = null
  const startVisualizer = () => {
    if (animFrameId !== null) return // already running
    const update = () => {
      // Stop rescheduling once context is gone; close() is the only exit.
      if (!audioContext || audioContext.state === 'closed' || !analyserNode) {
        animFrameId = null
        return
      }
      if (isPlaying.value) {
        // Watchdog: If audio clock has advanced past nextPlayTime + 0.15s,
        // all scheduled audio buffers have finished their physical playback duration.
        if (audioContext && nextPlayTime > 0 && audioContext.currentTime > nextPlayTime + 0.15) {
          activeSources = []
          nextPlayTime = 0
          isPlaying.value = false
          aiVolume.value = 0
        } else {
          const analyser = analyserNode
          if (!vizBuffer || vizBuffer.length !== analyser.frequencyBinCount) {
            vizBuffer = new Uint8Array(analyser.frequencyBinCount)
          }
          const buf: Uint8Array<ArrayBuffer> = vizBuffer
          analyser.getByteFrequencyData(buf)
          let sum = 0
          for (let i = 0; i < buf.length; i++) {
            sum += buf[i] ?? 0
          }
          const avg = buf.length > 0 ? sum / buf.length : 0
          aiVolume.value = Math.min(100, Math.round((avg / 128) * 100))
        }
        animFrameId = requestAnimationFrame(update)
      } else {
        aiVolume.value = 0
        // Idle: poll at low frequency instead of 60fps.
        animFrameId = window.setTimeout(() => {
          animFrameId = null
          startVisualizer()
        }, 250) as unknown as number
      }
    }
    update()
  }

  const playChunk = async (base64Data: string) => {
    const myGen = generation
    try {
      // Do not auto-create a context after close/interrupt: startCall owns
      // creation via initContext(). Pending chunks after stopAll/close bail out.
      if (myGen !== generation) return
      if (!audioContext || audioContext.state === 'closed' || !analyserNode) {
        // Context missing (e.g. after close): never resurrect here.
        return
      }
      if (audioContext.state === 'suspended') {
        try {
          await audioContext.resume()
        } catch {}
      }
      if (myGen !== generation) return
      if (!audioContext || !analyserNode) return

      // Decode base64 to Int16 then write directly to channel (no intermediate Float32Array/copy).
      const binary = atob(base64Data)
      const len = binary.length
      if (len < 2) return

      const bytes = new Uint8Array(len)
      for (let i = 0; i < len; i++) {
        bytes[i] = binary.charCodeAt(i)
      }
      const usableLen = len - (len % 2)
      const int16 = new Int16Array(bytes.buffer, 0, usableLen / 2)
      if (int16.length === 0) return

      // Create AudioBuffer (24kHz Mono from Gemini)
      // The browser AudioContext automatically resamples 24kHz to destination hardware rate
      const buffer = audioContext.createBuffer(1, int16.length, 24000)
      const ch = buffer.getChannelData(0)
      for (let i = 0; i < int16.length; i++) {
        ch[i] = (int16[i] ?? 0) / 32768.0
      }

      const source = audioContext.createBufferSource()
      source.buffer = buffer
      source.connect(analyserNode)

      if (myGen !== generation) return
      const now = audioContext.currentTime
      const startTime = Math.max(now, nextPlayTime)
      source.start(startTime)
      nextPlayTime = startTime + buffer.duration

      isPlaying.value = true
      activeSources.push(source)

      source.onended = () => {
        const idx = activeSources.indexOf(source)
        if (idx !== -1) {
          activeSources.splice(idx, 1)
        }
        if (activeSources.length === 0) {
          isPlaying.value = false
          aiVolume.value = 0
          nextPlayTime = 0
        }
      }
    } catch (err) {
      error('player.play_failed', { err: String(err) })
    }
  }

  const stopAll = () => {
    generation++
    activeSources.forEach((source) => {
      try {
        source.stop()
        source.disconnect()
      } catch (_) {}
    })
    activeSources = []
    nextPlayTime = 0
    isPlaying.value = false
    aiVolume.value = 0
  }

  const close = () => {
    stopAll()
    if (animFrameId !== null) {
      cancelAnimationFrame(animFrameId)
      clearTimeout(animFrameId)
      animFrameId = null
    }
    vizBuffer = null
    if (audioContext && audioContext.state !== 'closed') {
      audioContext.close()
      audioContext = null
    }
  }

  return {
    isPlaying,
    aiVolume,
    initContext,
    playChunk,
    stopAll,
    close,
  }
}

