# Latency benchmark

Measures the latency a learner actually feels: from the end of the user's turn
to the first audio byte from Kai, against the real Gemini Live API.

```bash
# 20 short turns, normal tool behaviour
cd backend && go run ./cmd/latencybench -turns 20 \
  -audio ../tools/latency-bench/audio/turn1.pcm -label normal

# Same, with the tool acknowledgement delayed 3s
cd backend && go run ./cmd/latencybench -turns 20 \
  -audio ../tools/latency-bench/audio/turn1.pcm -delay 3s -label slow
```

`audio/turn1.pcm` is 16kHz mono s16le speech ("Can I using a card"), generated
with espeak-ng and resampled with ffmpeg. Regenerate with:

```bash
espeak-ng -w /tmp/t.wav -s 150 "Can I using a card"
ffmpeg -y -i /tmp/t.wav -ar 16000 -ac 1 -f s16le audio/turn1.pcm
```

## Reading the output

`first_audio` is the number to watch. `tool_call` is when the correction frame
reached the browser. Turns with no tool call are the natural baseline: they are
the latency of the model alone.

The benchmark adds no production behaviour: the delay seam
(`SetToolResponseDelay`) is zero unless `-delay` is passed.
