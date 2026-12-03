#!/usr/bin/env bash
# Fail if any non-allowed model or REST generative endpoint appears in tracked source files.
#
# HARD CONSTRAINT: SINGLE MODEL ONLY
# The ONLY model allowed anywhere in Ziflo is `gemini-4-live`, through the Live API
# (WebSocket / BidiGenerateContent). No generative/REST endpoints (generateContent /
# streamGenerateContent) and no other models (flash, pro, etc.) are allowed.
#
# Allowed exceptions:
#   - This script itself (tools/check-no-models.sh)
#   - Model guard test (backend/internal/gemini/model_guard_test.go) which tests rejection
#   - Historical documentation in docs/superpowers/ explicitly documenting rejected models
#   - UI comments/styles mentioning visual flashing (e.g., color flash)
#
# Usage: ./tools/check-no-models.sh  (also wired as `make check-models`)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

# Tracked files only, excluding this script and the unit test verifying model rejection
files=$(git ls-files | grep -vE '^(tools/check-no-models\.sh|backend/internal/gemini/model_guard_test\.go|docs/superpowers/.*|v2_evaluation_review_report\.md)$')
fail=0

check() {
  local pattern="$1" label="$2"
  local hits
  # Filter out benign UI terms like 'color flash' or 'flash listening'
  hits=$(echo "$files" | xargs grep -InE "$pattern" 2>/dev/null | grep -viE 'colour flash|color flash|flash listening|flashes listening' || true)
  if [ -n "$hits" ]; then
    echo "FAIL: $label"
    echo "$hits"
    fail=1
  fi
}

# 1. Non-allowed Gemini models
check 'gemini-(1\.[0-9]|2\.[0-9]|3\.[0-9]|[5-9])[a-zA-Z0-9.-]*' 'Forbidden Gemini model (only gemini-4-live allowed)'
check 'gemini-[a-zA-Z0-9.-]*(flash|pro)\b' 'Forbidden flash/pro Gemini model variant'

# 2. REST generative endpoints (Live WebSocket BidiGenerateContent is allowed)
check '(:|\/)generateContent\b' 'REST generateContent endpoint (only Live WebSocket BidiGenerateContent allowed)'
check 'streamGenerateContent' 'REST streamGenerateContent endpoint'

# 3. Third-party model identifiers
check '\b(gpt-[0-9a-z.-]+|claude-[0-9a-z.-]+)\b' 'Third-party model identifier'

if [ "$fail" -ne 0 ]; then
  echo ""
  echo "Single-model constraint violation detected in tracked files."
  echo "The only allowed model is gemini-4-live over the Live WebSocket API."
  exit 1
fi
echo "OK: single-model constraint (gemini-4-live via Live WebSocket) satisfied."
