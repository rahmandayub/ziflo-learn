# Tahap 2 Correction Quality Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix STT-mishearing false positives, one-word over-flagging, and vague categories/rules in correction pipeline.

**Architecture:** Extend Gemini tool schema + prompt (STT-aware, max 2, why_wrong/rule split), add Go server-side validation filter (confidence/STT/identical/duplicate), update TS normalize + panel card + bubble width with legacy fallback.

**Tech Stack:** Go (backend/internal/gemini), TypeScript/Vue/Nuxt (app/utils, app/components/chat), node:test fixtures.

**Spec:** User message Tahap 2 (2026-11-01) — 10 backend/frontend/audit/test requirements. Do not touch mic/PTT/VAD (Tahap 3).

## Global Constraints

- Do not touch mic/PTT/VAD behavior (Tahap 3).
- Max 2 corrections per turn, most impactful first.
- Confidence threshold 0.6 for server-side drop.
- Backward compat: old saved/session data must still render.
- `other` category only as last resort.
- No punctuation/capitalization corrections (spoken input).

## Review Focus

- STT homophone in noisy transcript flagged as learner error (e.g. god/goat) — expect likely_stt_error + drop.
- One-word answer fitting question flagged MISSING VERB — expect correct/no error.
- Duplicate-word correction (cats, but cats) slipping through — expect dropped.
- Legacy saved item without why_wrong/confidence rendering blank — expect fallback to explanation/rule.
- likely_stt_error item getting Saved button — expect no save, subtle note only.

---

### Task 1: Backend schema + prompt (client.go, types.go)

**Files:**
- Modify: `backend/internal/gemini/types.go` (ErrorDetail struct)
- Modify: `backend/internal/gemini/client.go` (buildTools enum + pedagogicalRules + readLoop parse)
- Test: `backend/internal/gemini/client_test.go`, `backend/internal/gemini/correction_filter_test.go` (new)

**Interfaces:**
- Consumes: existing `ErrorDetail{SpanOriginal,SpanCorrected,Category,Rule,ExampleCorrect,ExampleIncorrect,RuleIDHint}`
- Produces: `ErrorDetail{+WhyWrong,Confidence,LikelySTTError}` + `FilterCorrections([]ErrorDetail)(kept,dropped)` + new tool enum list; frontend consumes same JSON keys.

- [ ] **Step 1: Write failing Go test** for new schema enum + parse of `original/corrected/why_wrong/confidence/likely_stt_error` and legacy `span_*` alias.
- [ ] **Step 2: Run** `go test ./internal/gemini/ -run TestNewSchema -v` Expected: FAIL (fields missing).
- [ ] **Step 3: Implement** `ErrorDetail` new fields + `buildTools()` enum `verb_form,preposition,article,word_form,word_choice,contraction,plural,word_order,missing_word,polite_phrase,spelling,vocabulary,other` + prompt rules (STT-aware, no punct/caps, short-answer ok, no identical/duplicate, empty list, max 2, beginner why_wrong/rule) keeping legacy parse.
- [ ] **Step 4: Run** same + `go test ./...` Expected: PASS.
- [ ] **Step 5: Commit** `feat(gemini): tahap2 correction schema and STT-aware prompt`.

### Task 2: Server-side validation filter

**Files:**
- Create: `backend/internal/gemini/correction_filter.go` (`FilterCorrections`, `IsDuplicateWordCorrection`, threshold 0.6)
- Test: `backend/internal/gemini/correction_filter_test.go`
- Modify: `backend/internal/gemini/client.go` readLoop to call filter + log dropped; `backend/internal/session/session.go` passthrough unchanged.

**Interfaces:**
- Consumes: `ErrorDetail` from Task 1.
- Produces: `FilterCorrections(errors []ErrorDetail) (kept, dropped []ErrorDetail)` used by readLoop.

- [ ] **Step 1: Write failing tests** for 5 cases: STT-error dropped, one-word valid kept (no-op filter keeps valid), identical orig==corr dropped, duplicate-word dropped, valid kept; confidence <0.6 dropped.
- [ ] **Step 2: Run** `go test ./internal/gemini/ -run TestFilter -v` Expected: FAIL.
- [ ] **Step 3: Implement** `correction_filter.go` + wire into readLoop with `log.Printf("[GEMINI] Dropped %d low-quality corrections")`.
- [ ] **Step 4: Run** full Go suite Expected: PASS.
- [ ] **Step 5: Commit** `feat(gemini): server-side correction validation filter`.

### Task 3: Frontend normalize + compat + card + bubble

**Files:**
- Modify: `app/utils/analysisValidator.ts` (ErrorCategory, ErrorSpan, normalizeCategory, parseAndValidateAnalysis STT/confidence filter + legacy compat)
- Modify: `app/components/chat/DesktopSidePanel.vue` (category labels, Why? shows why_wrong+rule, Maybe-misheard note, no save for STT)
- Modify: `app/components/chat/ChatStream.vue` (chip labels + bubble grow to max-width)
- Modify: `app/composables/useLiveSession.ts` (attach new fields, skip save for STT — no mic/VAD change)
- Modify: `app/composables/useSavedCorrections.ts` (guard likely_stt_error)
- Test: `tests/correction-quality-tahap2.test.mjs` (new)

**Interfaces:**
- Consumes: backend JSON from Tasks 1-2.
- Produces: rendered card `{chip, You said, corrected, why_wrong, rule in Why?}` + `normalizeCategory()` + golden docs.

- [ ] **Step 1: Write failing node:test** for normalize new list + unknown→other + legacy `missing_verb/tense/agreement/grammar/vocabulary` mapping; parse drops likely_stt_error/low-confidence/identical/duplicate; legacy without new fields renders via feedback fallback.
- [ ] **Step 2: Run** `node --test tests/correction-quality-tahap2.test.mjs` Expected: FAIL.
- [ ] **Step 3: Implement** validator + panel (why_wrong/rule in Why?, Maybe misheard, no save) + bubble CSS (`w-fit max-w-full` / grow to column max before wrap) + saved guard.
- [ ] **Step 4: Run** new test + `node --test tests/analysis-parser-validator.test.mjs tests/desktop-side-panel.test.mjs tests/chat-stream-design.test.mjs` Expected: PASS.
- [ ] **Step 5: Commit** `feat(ui): tahap2 normalize, panel card, bubble width, STT guard`.

### Task 4: Golden transcripts + audit + verification

**Files:**
- Create: `tests/fixtures/tahap2-golden-transcripts.md` (≥10: real errors, STT errors, one-word answers + expected outcomes)
- Modify: `tests/correction-quality-tahap2.test.mjs` to reference goldens (doc, not LLM call).
- Test: full `node --test tests/*.mjs` + `go test ./...` + `go vet`.

**Interfaces:**
- Consumes: Tasks 1-3 behavior.
- Produces: golden doc + audit list in final message.

- [ ] **Step 1: Write golden file** with 10 cases (cat/goat, goat one-word, hike/like, I'm contraction, + 6 more) and expected category/why_wrong/drop-or-keep.
- [ ] **Step 2: Run** full suites Expected: PASS (goldens are docs for manual prompt run).
- [ ] **Step 3: Audit** `grep -rn "butuh backend\|TODO\|coming soon\|FIXME" --include="*.vue" --include="*.ts" --include="*.go"` + hardcoded fake data scan; list file:line, do not fix unrelated.
- [ ] **Step 4: Commit** `test: tahap2 golden transcripts and quality fixtures`.
