class AudioRecorderProcessor extends AudioWorkletProcessor {
  constructor() {
    super();
    // Target sample rate for Gemini Multimodal Live API is 16kHz
    this.targetSampleRate = 16000;
    // 1280 samples at 16kHz is 80ms per chunk (Gemini Live spec: 20ms - 100ms)
    this.bufferSize = 1280;
    this.outputBuffer = new Int16Array(this.bufferSize);
    this.outputIndex = 0;

    // Resampling ratio: input sampleRate / target 16000
    // E.g., for 48kHz audioContext: 48000 / 16000 = 3.0
    // For 44.1kHz audioContext: 44100 / 16000 = 2.75625
    this.resampleRatio = sampleRate / this.targetSampleRate;
    this.resampleOffset = 0;
  }

  process(inputs) {
    const input = inputs[0];
    if (!input || !input[0]) return true;

    const channelData = input[0];
    const inLength = channelData.length;

    // Resample input Float32 samples from context rate to 16,000 Hz Linear PCM
    while (this.resampleOffset < inLength) {
      const idx = Math.floor(this.resampleOffset);
      const frac = this.resampleOffset - idx;
      const s0 = channelData[idx];
      const s1 = idx + 1 < inLength ? channelData[idx + 1] : s0;

      // Linear interpolation between consecutive samples
      const sample = s0 + frac * (s1 - s0);

      // Clamp to [-1.0, 1.0] and convert to 16-bit signed integer (Little-Endian)
      const clamped = Math.max(-1, Math.min(1, sample));
      this.outputBuffer[this.outputIndex++] = clamped < 0 ? clamped * 0x8000 : clamped * 0x7fff;

      if (this.outputIndex >= this.bufferSize) {
        this.flush();
      }

      this.resampleOffset += this.resampleRatio;
    }

    this.resampleOffset -= inLength;
    return true;
  }

  flush() {
    // Calculate RMS volume amplitude from Int16 samples
    let sumSquares = 0;
    for (let i = 0; i < this.outputIndex; i++) {
      const normalized = this.outputBuffer[i] / 32768.0;
      sumSquares += normalized * normalized;
    }
    const rms = Math.sqrt(sumSquares / this.outputIndex);

    // Transferable ArrayBuffer
    const pcmBuffer = this.outputBuffer.buffer.slice(0, this.outputIndex * 2);

    this.port.postMessage(
      {
        buffer: pcmBuffer,
        rms: rms,
      },
      [pcmBuffer]
    );

    // Reset buffer
    this.outputBuffer = new Int16Array(this.bufferSize);
    this.outputIndex = 0;
  }
}

registerProcessor('audio-recorder-processor', AudioRecorderProcessor);
