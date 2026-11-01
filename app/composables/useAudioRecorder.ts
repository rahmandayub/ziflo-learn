import { ref } from 'vue'
import { info, warn, error } from '~/utils/logger'

export function useAudioRecorder() {
  const isRecording = ref(false)
  const volume = ref(0)
  const isMuted = ref(false)

  let audioContext: AudioContext | null = null
  let mediaStream: MediaStream | null = null
  let workletNode: AudioWorkletNode | null = null
  let analyserNode: AnalyserNode | null = null
  let animFrameId: number | null = null
  let vizBuffer: Uint8Array<ArrayBuffer> | null = null

  // Optional: fired when the capture stream dies underneath us (device
  // unplugged, permission revoked). MediaStreamTrack.onended is not universal,
  // so useLiveSession also guards via visibilitychange and getUserMedia errors.
  const startRecording = async (
    onChunk: (pcmBuffer: ArrayBuffer, rms: number) => void,
    onStreamEnded?: () => void
  ) => {
    if (isRecording.value) return

    try {
      // Request mic with echo cancellation & noise suppression
      mediaStream = await navigator.mediaDevices.getUserMedia({
        audio: {
          channelCount: 1,
          echoCancellation: true,
          noiseSuppression: true,
          autoGainControl: true,
        },
      })

      // Initialize AudioContext using system/hardware rate.
      // AudioWorkletProcessor automatically resamples to 16,000 Hz PCM.
      audioContext = new (window.AudioContext || (window as any).webkitAudioContext)()

      if (audioContext.state === 'suspended') {
        await audioContext.resume()
      }

      // Load AudioWorklet (respect <base href> / sub-path deploys instead of hardcoded root)
      // document.baseURI honors Nuxt app.baseURL and CDN prefixes.
      let workletUrl = '/audio-processor.js'
      try {
        if (typeof document !== 'undefined' && document.baseURI) {
          workletUrl = new URL('audio-processor.js', document.baseURI).toString()
        }
      } catch {
        workletUrl = '/audio-processor.js'
      }
      await audioContext.audioWorklet.addModule(workletUrl)

      const sourceNode = audioContext.createMediaStreamSource(mediaStream)
      workletNode = new AudioWorkletNode(audioContext, 'audio-recorder-processor')

      // Setup analyser for visualizer
      analyserNode = audioContext.createAnalyser()
      analyserNode.fftSize = 256
      sourceNode.connect(analyserNode)

      workletNode.port.onmessage = (event: MessageEvent<{ buffer: ArrayBuffer; rms: number }>) => {
        if (!isMuted.value && isRecording.value && event.data) {
          const pcm: ArrayBuffer = event.data.buffer
          onChunk(pcm, event.data.rms)
        }
      }

      // Track-level death (unplug / OS revoke). Not fired on every platform, so
      // it is one of several lost-mic fallbacks, never the only one.
      mediaStream.getTracks().forEach((track) => {
        track.onended = () => {
          if (!isRecording.value) return
          warn('recorder.track_ended')
          stopRecording()
          try {
            onStreamEnded?.()
          } catch (err) {
            error('recorder.stream_ended_handler_threw', { err: String(err) })
          }
        }
      })

      sourceNode.connect(workletNode)

      // CRITICAL FIX FOR CHROMIUM:
      // Chrome's audio engine uses a pull-architecture. If an AudioWorkletNode's output
      // is not connected downstream to destination, Chrome prunes it from the render graph,
      // meaning process() is NEVER called.
      // We route it through a 0-gain node into destination to force continuous pulling without feedback.
      const muteGain = audioContext.createGain()
      muteGain.gain.value = 0
      workletNode.connect(muteGain)
      muteGain.connect(audioContext.destination)

      isRecording.value = true
      info('recorder.started', { sample_rate: 16000 })

      // Start volume meter loop (reuse buffer to avoid per-frame GC churn)
      const updateVolume = () => {
        if (!analyserNode || !isRecording.value) return
        if (isMuted.value) {
          volume.value = 0
          animFrameId = requestAnimationFrame(updateVolume)
          return
        }
        const analyser: AnalyserNode = analyserNode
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
        // Normalize 0 - 100
        volume.value = Math.min(100, Math.round((avg / 128) * 100))

        animFrameId = requestAnimationFrame(updateVolume)
      }
      updateVolume()
    } catch (err) {
      error('recorder.start_failed', { err: String(err) })
      stopRecording()
      throw err
    }
  }

  const stopRecording = () => {
    isRecording.value = false
    volume.value = 0
    vizBuffer = null

    if (animFrameId) {
      cancelAnimationFrame(animFrameId)
      animFrameId = null
    }

    if (workletNode) {
      workletNode.disconnect()
      workletNode = null
    }

    if (analyserNode) {
      analyserNode.disconnect()
      analyserNode = null
    }

    if (mediaStream) {
      mediaStream.getTracks().forEach((track) => track.stop())
      mediaStream = null
    }

    if (audioContext) {
      audioContext.close()
      audioContext = null
    }
  }

  const toggleMute = () => {
    isMuted.value = !isMuted.value
    if (isMuted.value) volume.value = 0
  }

  return {
    isRecording,
    volume,
    isMuted,
    startRecording,
    stopRecording,
    toggleMute,
  }
}

