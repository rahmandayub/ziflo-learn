#!/usr/bin/env bash
# Fail if a real-looking API key or credential appears in tracked files.
#
# What it catches:
#   - bare Gemini keys: AIza + 20 or more base64 chars (real keys are ~35)
#   - key=AIza... / ?key=... query strings
#   - x-goog-api-key headers
#
# What it ignores:
#   - test fixtures containing SECRET, FAKE, EXAMPLE, TEST, PLACEHOLDER
#   - ignored directories (node_modules, .git, .nuxt, .output, runs/, out/)
#
# Usage: ./tools/check-no-keys.sh  (also wired as `make check-keys`)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# Tracked files only, so local backend/.env (ignored) never fails CI.
# The script itself is excluded: it names the patterns it scans for.
files=$(git ls-files | grep -v '^tools/check-no-keys.sh$')
fail=0

check() {
  local pattern="$1" label="$2"
  local hits
  hits=$(echo "$files" | xargs grep -InE "$pattern" 2>/dev/null | grep -viE 'SECRET|FAKE|EXAMPLE|TEST|PLACEHOLDER' || true)
  if [ -n "$hits" ]; then
    echo "FAIL: $label"
    echo "$hits"
    fail=1
  fi
}

check 'AIza[0-9A-Za-z_-]{20,}' 'bare Gemini key-shaped value'
check '(\?|&)key=AIza[0-9A-Za-z_-]{10,}' '?key= credential in URL'
check 'x-goog-api-key:[[:space:]]*AIza[0-9A-Za-z_-]{10,}' 'x-goog-api-key header'

if [ "$fail" -ne 0 ]; then
  echo ""
  echo "Credential-shaped material found in tracked files."
  echo "Scrub the value; never commit keys. Test fixtures must contain SECRET/FAKE."
  exit 1
fi
echo "OK: no key-shaped material in tracked files."
