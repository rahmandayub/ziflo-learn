# Gemini Live Tool-Calling Suggestions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Generate scaffolding response suggestions directly via Gemini Live (`gemini-3.8-live`) tool calling inside the live WebSocket session, eliminating the secondary REST model (`gemini-2.5-flash`), eliminating `/api/suggest-help`, and providing instant suggestion display when silence is detected.

**Architecture:** Gemini Live (`gemini-3.8-live`) calls `report_learning_feedback` on every turn; its parameters are expanded to include `suggestions` (stage 1 hints, stage 2 sentence starters, stage 3 full responses with Indonesian translations). The backend forwards this in the `learning_feedback` WebSocket message. The frontend stores it in memory so that when silence timers expire or "Need help?" is tapped, suggestions display instantly with zero HTTP network calls.

**Tech Stack:** Go (WebSocket backend, Gorilla websocket), Nuxt 4 / Vue 3 (frontend composables), Google Gemini Live API.

**Spec:** [docs/superpowers/specs/2026-10-31-live-suggest-tool-calling-design.md](file:///home/rahmandayub/Projects/ziflo/docs/superpowers/specs/2026-10-31-live-suggest-tool-calling-design.md)

## Global Constraints
- Single model architecture: only `gemini-3.8-live` across the application.
- No HTTP requests triggered during frontend silence timer expiration.
- Scaffolding stages 1, 2, and 3 must provide Indonesian translations (`translation_id`) for Beginner and Intermediate levels.
- All existing tests in `tests/*.mjs` and `backend/...` must remain green.

## Review Focus
1. First turn greeting: Kai kickoff greeting prompts `report_learning_feedback` so suggestions exist before the learner speaks.
2. Graceful fallback: If Gemini Live omits `suggestions` in a turn, the frontend falls back seamlessly to level-appropriate local suggestions.
3. Translation toggle: "Arti ID" displays Indonesian translations on suggestion chips and active banner without UI clipping.
4. Silence mode compatibility: "Try without help (extend timer)" continues working with the new in-memory suggestion delivery.
5. Clean removal: Zero leftover references to `POST /api/suggest-help` or `GEMINI_SUGGEST_MODEL`.

---

### Task 1: Backend Tool Schema & Data Structures

**Files:**
- Modify: `backend/internal/gemini/types.go`
- Modify: `backend/internal/gemini/client.go`
- Test: `backend/internal/gemini/client_test.go`
- Test: `backend/internal/gemini/types_test.go`

**Interfaces:**
- Produces: `TurnSuggestions` and `SuggestionItem` in `gemini.LearningFeedbackData` and `gemini.ServerMessage`.
- Tool parameter: `suggestions` object in `report_learning_feedback` tool declaration.

- [ ] **Step 1: Write failing tests in `client_test.go` and `types_test.go`**

Add tests verifying that `buildTools()` declares `suggestions` with `stage_1`, `stage_2`, `stage_3` properties, and that `LearningFeedbackData` unmarshals `suggestions` properly.

- [ ] **Step 2: Run tests to verify failure**

Run: `cd backend && go test -v ./internal/gemini/...`
Expected: FAIL due to missing fields.

- [ ] **Step 3: Implement data structures and schema in `types.go` and `client.go`**

1. Define `TurnSuggestions` with `Stage1 []SuggestionItem`, `Stage2 []SuggestionItem`, `Stage3 []SuggestionItem`.
2. Add `Suggestions *TurnSuggestions` to `LearningFeedbackData` and `ServerMessage`.
3. Update `buildTools()` to include `suggestions` schema under `report_learning_feedback`.
4. Parse `suggestions` in `client.go` when `report_learning_feedback` tool call is received.

- [ ] **Step 4: Run tests to verify pass**

Run: `cd backend && go test -v ./internal/gemini/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/gemini/
git commit -m "feat(backend): add suggestions schema to report_learning_feedback tool"
```

---

### Task 2: Pedagogical Rules & Session Message Forwarding

**Files:**
- Modify: `backend/internal/gemini/client.go:130-150`
- Modify: `backend/internal/session/session.go:280-310,545-565`
- Test: `backend/internal/session/session_test.go`

**Interfaces:**
- Consumes: `LearningFeedbackData.Suggestions` from Task 1.
- Produces: `ServerMessage{Type: "learning_feedback", Suggestions: ...}` delivered over WebSocket.

- [ ] **Step 1: Write failing test in `session_test.go`**

Assert that `handleLearningFeedback` forwards `Suggestions` in the `learning_feedback` `ServerMessage`.

- [ ] **Step 2: Run test to verify failure**

Run: `cd backend && go test -v ./internal/session/...`
Expected: FAIL (Suggestions not forwarded).

- [ ] **Step 3: Implement prompt updates and forwarding**

1. In `client.go`, update pedagogical rules so Kai is instructed to provide `suggestions` (stage 1 hint, stage 2 starter, stage 3 full sentences with `translation_id` for Beginner/Intermediate) for Kai's next question.
2. In `session.go` kickoff greeting prompt, add instruction to call `report_learning_feedback` with `suggestions` for the greeting question.
3. In `session.go:handleLearningFeedback`, forward `Suggestions: data.Suggestions` in `ServerMessage`.

- [ ] **Step 4: Run tests to verify pass**

Run: `cd backend && go test -v ./internal/session/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/gemini/client.go backend/internal/session/
git commit -m "feat(backend): prompt Gemini Live for suggestions and forward via WebSocket"
```

---

### Task 3: Remove Secondary REST Model & Endpoint

**Files:**
- Modify: `backend/cmd/server/main.go`
- Modify: `backend/internal/config/config.go`
- Modify: `backend/.env.example`
- Modify: `backend/.env`
- Modify: `backend/internal/gemini/suggest.go`
- Modify: `backend/internal/gemini/suggest_test.go`

**Interfaces:**
- Removes: `/api/suggest-help` HTTP endpoint and `GEMINI_SUGGEST_MODEL`.

- [ ] **Step 1: Write test / verification check**

Verify `backend/bin/server` builds and that no references to `GEMINI_SUGGEST_MODEL` or `/api/suggest-help` remain.

- [ ] **Step 2: Remove endpoint and config**

1. Remove `/api/suggest-help` handler from `cmd/server/main.go`.
2. Remove `SuggestModel` from `config/config.go` and `.env` / `.env.example`.
3. In `suggest.go`, retain only `GenerateFallbackSuggestions` and remove `FetchHelpSuggestions` REST caller.
4. Clean up `suggest_test.go`.

- [ ] **Step 3: Verify backend builds cleanly**

Run: `cd backend && go test ./... && go build -o bin/server ./cmd/server`
Expected: PASS with no compile errors.

- [ ] **Step 4: Commit**

```bash
git add backend/
git commit -m "refactor(backend): remove suggest-help REST endpoint and secondary model config"
```

---

### Task 4: Frontend Live Session & Help Suggestions In-Memory Integration

**Files:**
- Modify: `app/composables/useLiveSession.ts`
- Modify: `app/composables/useHelpSuggestions.ts`
- Modify: `app/components/chat/ChatPage.vue`
- Test: `tests/help-suggestions-timer.test.mjs`

**Interfaces:**
- Consumes: `learning_feedback` WebSocket message containing `suggestions: { stage_1, stage_2, stage_3 }`.
- Produces: Instant in-memory `currentSuggestions` in `useHelpSuggestions`.

- [ ] **Step 1: Write failing frontend test in `tests/help-suggestions-timer.test.mjs`**

Add tests verifying:
1. `useHelpSuggestions` consumes live turn suggestions directly from reactive state.
2. No fetch call to `/api/suggest-help` is made.

- [ ] **Step 2: Run test to verify failure**

Run: `node tests/help-suggestions-timer.test.mjs`
Expected: FAIL.

- [ ] **Step 3: Implement in-memory suggestion handling**

1. In `useLiveSession.ts`, add `currentTurnSuggestions = ref<TurnSuggestions | null>(null)` and update it whenever a `learning_feedback` message with `suggestions` arrives.
2. In `useHelpSuggestions.ts`:
   - Accept `turnSuggestions: Ref<TurnSuggestions | null | undefined>`.
   - Remove `fetchSuggestions()` HTTP call and `AbortController`.
   - When timer fires or stage advances, immediately load suggestions from `turnSuggestions.value` for `stage` (or local fallback if null).
3. In `ChatPage.vue`, pass `currentTurnSuggestions` from `useLiveSession` into `useHelpSuggestions`.

- [ ] **Step 4: Run tests to verify pass**

Run: `node tests/help-suggestions-timer.test.mjs`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add app/ tests/
git commit -m "feat(frontend): consume Gemini Live suggestions from WebSocket memory"
```

---

### Task 5: Full System Verification & Regression Testing

**Files:**
- Test: All `tests/*.mjs`
- Test: `backend/...`

- [ ] **Step 1: Run backend tests and vet**

Run: `make vet && cd backend && go test -v ./...`
Expected: PASS with 0 vet issues.

- [ ] **Step 2: Run all frontend test suites**

Run: `for f in tests/*.mjs; do echo "=== $f ==="; node "$f"; done`
Expected: All 16+ suites PASS.

- [ ] **Step 3: Run full production build**

Run: `make build`
Expected: Backend binary and Nuxt production build succeed without errors.

- [ ] **Step 4: Commit and finalize**

```bash
git add .
git commit -m "chore: verify live tool-calling suggestions architecture"
```

