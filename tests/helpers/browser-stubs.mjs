/**
 * Minimal browser stand-ins so the real live-session composable can be driven
 * from node:test.
 *
 * The store opens the microphone and an AudioContext in startCall(). These
 * fakes satisfy those calls without Web Audio, and the WebSocket fake is how a
 * test delivers server frames. Nothing here changes app behaviour: it only
 * provides the platform the browser would.
 */

class FakeParam {
  constructor() {
    this.value = 0
  }
}

class FakeNode {
  connect() {
    return this
  }
  disconnect() {}
}

class FakeAnalyser extends FakeNode {
  constructor() {
    super()
    this.fftSize = 256
    this.frequencyBinCount = 128
  }
  getByteFrequencyData(buf) {
    buf.fill(0)
  }
}

class FakeAudioContext {
  constructor() {
    this.state = 'running'
    this.sampleRate = 48000
    this.currentTime = 0
    this.destination = new FakeNode()
    this.audioWorklet = { addModule: async () => {} }
  }
  async resume() {}
  async close() {
    this.state = 'closed'
  }
  createMediaStreamSource() {
    return new FakeNode()
  }
  createAnalyser() {
    return new FakeAnalyser()
  }
  createGain() {
    const node = new FakeNode()
    node.gain = new FakeParam()
    return node
  }
  createBuffer() {
    return { getChannelData: () => new Float32Array(1) }
  }
  createBufferSource() {
    const node = new FakeNode()
    node.buffer = null
    node.start = () => {}
    node.stop = () => {}
    return node
  }
  async decodeAudioData() {
    return { duration: 0.01, getChannelData: () => new Float32Array(1) }
  }
}

class FakeAudioWorkletNode {
  constructor() {
    this.port = { onmessage: null }
  }
  connect() {}
  disconnect() {}
}

class FakeTrack {
  constructor() {
    this.onended = null
    this.stopped = false
  }
  stop() {
    this.stopped = true
  }
}

class FakeStream {
  constructor() {
    this.tracks = [new FakeTrack()]
  }
  getTracks() {
    return this.tracks
  }
}

export function installBrowserStubs() {
  const saved = {
    window: globalThis.window,
    navigator: globalThis.navigator,
    AudioContext: globalThis.AudioContext,
    AudioWorkletNode: globalThis.AudioWorkletNode,
    requestAnimationFrame: globalThis.requestAnimationFrame,
    cancelAnimationFrame: globalThis.cancelAnimationFrame,
    useRuntimeConfig: globalThis.useRuntimeConfig,
    localStorage: globalThis.localStorage,
  }

  const store = new Map()
  globalThis.localStorage = {
    getItem: (k) => (store.has(k) ? store.get(k) : null),
    setItem: (k, v) => store.set(k, String(v)),
    removeItem: (k) => store.delete(k),
    clear: () => store.clear(),
  }

  globalThis.window = globalThis
  globalThis.AudioContext = FakeAudioContext
  globalThis.AudioWorkletNode = FakeAudioWorkletNode
  // Never schedule the meter loop: a no-op keeps the test from spinning.
  globalThis.requestAnimationFrame = () => 0
  globalThis.cancelAnimationFrame = () => {}

  Object.defineProperty(globalThis, 'navigator', {
    value: {
      maxTouchPoints: 0,
      mediaDevices: {
        getUserMedia: async () => new FakeStream(),
      },
    },
    configurable: true,
    writable: true,
  })

  // Nuxt auto-import. Empty wsUrl makes the store pick the loopback default,
  // which the fake WebSocket intercepts.
  globalThis.useRuntimeConfig = () => ({ public: { wsUrl: '', debug: false } })

  return () => {
    globalThis.window = saved.window
    globalThis.AudioContext = saved.AudioContext
    globalThis.AudioWorkletNode = saved.AudioWorkletNode
    globalThis.requestAnimationFrame = saved.requestAnimationFrame
    globalThis.cancelAnimationFrame = saved.cancelAnimationFrame
    globalThis.useRuntimeConfig = saved.useRuntimeConfig
    globalThis.localStorage = saved.localStorage
    Object.defineProperty(globalThis, 'navigator', {
      value: saved.navigator,
      configurable: true,
      writable: true,
    })
  }
}
