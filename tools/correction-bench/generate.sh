#!/bin/bash
# Deterministic TTS fixtures for the audio correction benchmark.
#
# The manifest (audio/manifest.json) is the single source of truth: this
# script synthesises one PCM file per entry with a pinned voice and speed,
# then resamples to the 16kHz mono s16le format the Live session consumes.
# Re-running with the same espeak-ng version reproduces the files byte for
# byte (modulo ffmpeg container headers, which do not affect the samples).
#
# Usage:
#   tools/correction-bench/generate.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
MANIFEST="$ROOT/audio/manifest.json"

command -v espeak-ng >/dev/null || { echo "espeak-ng is required" >&2; exit 1; }
command -v ffmpeg >/dev/null || { echo "ffmpeg is required" >&2; exit 1; }

count=$(python3 -c "import json; print(len(json.load(open('$MANIFEST'))))")
echo "Synthesising $count fixtures from $MANIFEST"

i=0
python3 - "$MANIFEST" "$ROOT/audio" <<'EOF'
import json, subprocess, sys

manifest_path, audio_dir = sys.argv[1], sys.argv[2]
entries = json.load(open(manifest_path))
for e in entries:
    wav = f"{audio_dir}/{e['file']}.wav"
    pcm = f"{audio_dir}/{e['file']}"
    subprocess.run(
        ["espeak-ng", "-v", "en", "-s", "150", "-w", wav, e["text"]],
        check=True,
    )
    subprocess.run(
        ["ffmpeg", "-y", "-v", "error", "-i", wav,
         "-ar", "16000", "-ac", "1", "-f", "s16le", pcm],
        check=True,
    )
    subprocess.run(["rm", "-f", wav], check=True)
    print(f"  {e['file']}  {e['text']!r}")
EOF

echo "Done. $(ls "$ROOT"/audio/*.pcm | wc -l) fixtures in $ROOT/audio"
