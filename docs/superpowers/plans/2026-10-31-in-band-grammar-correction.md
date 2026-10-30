# In-Band Grammar Correction & Learning Tips Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn static UI placeholders into a fully functional, context-aware grammar correction and learning tips engine using in-band Gemini Live function calling, scoped to English learning for MVP with language picker removed.

**Architecture:** Extend the Gemini Live Bidi protocol in Go with the `report_learning_feedback` tool declaration and instant `toolResponse` acknowledgment to keep voice audio latency sub-second. Route feedback over the client WebSocket to the Vue frontend, where `useLiveSession` assigns corrections and learning tips to the latest user turn, activating existing coral inline annotations and yellow tip chips in `ChatStream.vue`. Remove the language selector from the UI for the English-only MVP.

**Tech Stack:** Go (Gorilla WebSocket, Gemini Multimodal Live API `v1alpha`), Nuxt 3 (Vue 3, TypeScript, Tailwind CSS), Node.js `node:test` test runner.

**Spec:** `docs/superpowers/specs/2026-10-31-in-band-grammar-correction-design.md`

## Global Constraints

- **Language Scope:** English only for MVP. Target language is locked to "English"; the language selector in `SettingsPopover.vue` is removed.
- **Latency Guarantee:** When Gemini invokes `report_learning_feedback`, the Go backend must immediately reply with `{"status": "ok"}` via `BidiToolResponseMessage` before doing other work to prevent voice stalls.
- **No Verbal Leakage:** The system instruction prompt must strictly forbid Kai from reading out or explaining grammar corrections in spoken audio turns.
- **Pedagogical Throttling:** Gemini must emit at most one high-impact correction per conversational turn.
- **Turn Correlation:** Feedback binds to the latest user message (`messages.findLast(m => m.role === 'user')`).
- **UI Preservation:** Maintain existing Tailwind tokens and layout in `ChatStream.vue` (`splitCorrection`, coral replacement, and yellow feedback chip).

## Review Focus

- **Trailing punctuation on `original`:** If Gemini returns `"go."` or `"market,"`, punctuation must be trimmed so `splitCorrection`'s word boundary regex `\b(${escaped})\b` matches.
- **Untranscribed voice capture unhiding:** If a voice note has `text: ""` and `hidden: true`, arriving feedback must unhide the message so the "Voice note" bubble and yellow chip render.
- **Tool response write deadline:** Sending `toolResponse` to Gemini must use a 3-second write deadline so a network pause does not block the read loop.
- **Clean session initialization:** Live sessions must start with an empty conversation stream instead of hardcoded static mock bubbles.
- **Graceful handling of missing fields:** Malformed or missing arguments in `fc.Args` must not panic or drop the WebSocket connection.

---

### Task 1: Remove Language Selector from UI (English-Only MVP)

**Files:**
- Modify: `app/components/chat/SettingsPopover.vue:210-245`
- Modify: `app/components/chat/WelcomeView.vue:150-160`
- Modify: `app/composables/useLiveSession.ts:85-95`
- Create: `tests/settings-language-removal.test.mjs`

**Interfaces:**
- Consumes: `SettingsPopover.vue`, `WelcomeView.vue`, `useLiveSession.ts`
- Produces: `targetLanguage` locked to `'English'`, language picker `<select>` removed from `SettingsPopover.vue`, `WelcomeView.vue` footer button showing user level cleanly (e.g. `English · Intermediate`).

- [ ] **Step 1: Write the failing test for language selector removal**

```javascript
// tests/settings-language-removal.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('SettingsPopover does not contain language selection dropdown', () => {
  const popover = readFileSync('app/components/chat/SettingsPopover.vue', 'utf8')
  assert.doesNotMatch(
    popover,
    /<option>Japanese<\/option>/,
    'SettingsPopover must not offer other languages in English-only MVP'
  )
  assert.doesNotMatch(
    popover,
    /<select[^>]*v-model="targetLanguage"[^>]*>/,
    'SettingsPopover must not have a targetLanguage select dropdown'
  )
})

test('useLiveSession pins targetLanguage to English', () => {
  const session = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  assert.match(
    session,
    /const targetLanguage = ref\('English'\)/,
    'useLiveSession must initialize targetLanguage to English'
  )
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node tests/settings-language-removal.test.mjs`  
Expected: FAIL (language select still present in `SettingsPopover.vue`)

- [ ] **Step 3: Remove language selector from `SettingsPopover.vue`**

Remove the Language selector row (lines 209–244) from `app/components/chat/SettingsPopover.vue`. Keep the user level / difficulty picker and mic mode settings intact. In `WelcomeView.vue`, keep the clean display `English · {{ userLevel }}`.

- [ ] **Step 4: Run test to verify it passes**

Run: `node tests/settings-language-removal.test.mjs`  
Expected: PASS

- [ ] **Step 5: Run existing tests to ensure no regressions**

Run: `node tests/settings-modal.test.mjs && node tests/live-session-reducer.test.mjs`  
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/SettingsPopover.vue tests/settings-language-removal.test.mjs
git commit -m "feat(ui): remove language picker for English-only MVP"
```

---

### Task 2: Backend Protocol & Tool Calling Data Types (`backend/internal/gemini/types.go`)

**Files:**
- Modify: `backend/internal/gemini/types.go:1-120`
- Create: `backend/internal/gemini/types_test.go`

**Interfaces:**
- Consumes: Standard Go `encoding/json`
- Produces:
  - `Tool`, `FunctionDeclaration`, `SchemaParameters`, `SchemaProperty` in `SetupConfig.Tools`
  - `BidiToolCall`, `FunctionCall` in `BidiServerResponse.ToolCall`
  - `BidiToolResponseMessage`, `ToolResponse`, `FunctionResponse`
  - `CorrectionDetail`, `ServerMessage.Correction`, `ServerMessage.Feedback`

- [ ] **Step 1: Write the failing test for tool calling types serialization**

```go
// backend/internal/gemini/types_test.go
package gemini

import (
	"encoding/json"
	"testing"
)

func TestBidiToolCallUnmarshal(t *testing.T) {
	raw := `{
		"toolCall": {
			"functionCalls": [{
				"id": "call-123",
				"name": "report_learning_feedback",
				"args": {
					"original": "go",
					"replacement": "went",
					"feedback": "Try 'went' for past actions",
					"category": "tense"
				}
			}]
		}
	}`

	var resp BidiServerResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("Failed to unmarshal BidiServerResponse: %v", err)
	}

	if resp.ToolCall == nil {
		t.Fatal("Expected ToolCall to be non-nil")
	}
	if len(resp.ToolCall.FunctionCalls) != 1 {
		t.Fatalf("Expected 1 function call, got %d", len(resp.ToolCall.FunctionCalls))
	}
	fc := resp.ToolCall.FunctionCalls[0]
	if fc.ID != "call-123" || fc.Name != "report_learning_feedback" {
		t.Errorf("Unexpected function call: %+v", fc)
	}
	if fc.Args["original"] != "go" || fc.Args["replacement"] != "went" {
		t.Errorf("Unexpected args: %+v", fc.Args)
	}
}

func TestBidiToolResponseMarshal(t *testing.T) {
	msg := BidiToolResponseMessage{
		ToolResponse: ToolResponse{
			FunctionResponses: []FunctionResponse{
				{
					ID:       "call-123",
					Response: map[string]interface{}{"status": "ok"},
				},
			},
		},
	}

	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Failed to marshal BidiToolResponseMessage: %v", err)
	}
	expected := `{"toolResponse":{"functionResponses":[{"id":"call-123","response":{"status":"ok"}}]}}`
	if string(b) != expected {
		t.Errorf("Expected %s, got %s", expected, string(b))
	}
}

func TestServerMessageWithCorrection(t *testing.T) {
	msg := ServerMessage{
		Type: "learning_feedback",
		Correction: &CorrectionDetail{
			Original:    "go",
			Replacement: "went",
		},
		Feedback: "Try 'went' for past actions",
	}

	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("Failed to marshal ServerMessage: %v", err)
	}

	var parsed ServerMessage
	if err := json.Unmarshal(b, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal ServerMessage: %v", err)
	}
	if parsed.Type != "learning_feedback" || parsed.Correction.Original != "go" {
		t.Errorf("Unexpected unmarshaled server message: %+v", parsed)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd backend && go test ./internal/gemini -v`  
Expected: FAIL (unresolved types `Tool`, `BidiToolCall`, etc.)

- [ ] **Step 3: Define tool calling types in `backend/internal/gemini/types.go`**

Add `Tool`, `FunctionDeclaration`, `SchemaParameters`, `SchemaProperty`, `BidiToolCall`, `FunctionCall`, `BidiToolResponseMessage`, `ToolResponse`, `FunctionResponse`, `CorrectionDetail` as specified in Section 5.1 of the design doc. Update `SetupConfig` and `ServerMessage`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd backend && go test ./internal/gemini -v`  
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add backend/internal/gemini/types.go backend/internal/gemini/types_test.go
git commit -m "feat(backend): add tool calling and learning feedback types for Gemini Live"
```

---

### Task 3: Gemini Live Client Tool Declaration & Read Loop (`backend/internal/gemini/client.go`)

**Files:**
- Modify: `backend/internal/gemini/client.go:1-300`
- Create: `backend/internal/gemini/client_test.go`

**Interfaces:**
- Consumes: `ClientCallbacks`, `BidiSetupMessage`, `BidiServerResponse.ToolCall`
- Produces:
  - `ClientCallbacks.OnLearningFeedback(original, replacement, feedback, category string)`
  - `SendToolResponse(id string, response map[string]interface{}) error`
  - In `SendSetupWithResume`: populates `SetupConfig.Tools` with `report_learning_feedback` schema and English pedagogical rules in `SystemInstruction`.
  - In `readLoop()`: detects `resp.ToolCall`, immediately calls `SendToolResponse`, trims any punctuation from `original`, and fires `OnLearningFeedback`.

- [ ] **Step 1: Write the failing test for tool declaration and response handling**

```go
// backend/internal/gemini/client_test.go
package gemini

import (
	"strings"
	"testing"
)

func TestReportLearningFeedbackToolDeclaration(t *testing.T) {
	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	tools := client.buildTools()

	if len(tools) != 1 {
		t.Fatalf("Expected 1 tool declared, got %d", len(tools))
	}
	if len(tools[0].FunctionDeclarations) != 1 {
		t.Fatalf("Expected 1 function declaration, got %d", len(tools[0].FunctionDeclarations))
	}
	decl := tools[0].FunctionDeclarations[0]
	if decl.Name != "report_learning_feedback" {
		t.Errorf("Expected tool name 'report_learning_feedback', got %s", decl.Name)
	}
	if decl.Parameters == nil || decl.Parameters.Properties["original"].Type != "STRING" {
		t.Error("Missing 'original' parameter in tool declaration")
	}
}

func TestSanitizeOriginalPunctuation(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"go.", "go"},
		{",market", "market"},
		{"went!", "went"},
		{" buy ", "buy"},
		{"don't", "don't"}, // keep apostrophe
	}

	for _, c := range cases {
		out := sanitizeOriginal(c.input)
		if out != c.expected {
			t.Errorf("sanitizeOriginal(%q) = %q; expected %q", c.input, out, c.expected)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd backend && go test ./internal/gemini -run TestReportLearningFeedback -v`  
Expected: FAIL (`buildTools` or `sanitizeOriginal` not defined)

- [ ] **Step 3: Implement tool builder, sanitization, and read loop handling in `client.go`**

1. Add `OnLearningFeedback func(original, replacement, feedback, category string)` to `ClientCallbacks`.
2. Implement `buildTools() []Tool` defining the `report_learning_feedback` function declaration with schema for `original`, `replacement`, `feedback`, `category`.
3. Implement `sanitizeOriginal(s string) string` to trim whitespace and trailing/leading punctuation (`.,!?;:"`).
4. In `SendSetupWithResume`, set `setupMsg.Setup.Tools = c.buildTools()` and append the English pedagogical rules (Section 5.2 of design doc) to `systemPrompt`.
5. Implement `SendToolResponse(id string, response map[string]interface{}) error` with a 3-second write deadline.
6. In `readLoop()`, handle `resp.ToolCall`:
   - Send `SendToolResponse` immediately.
   - For each `fc` with `Name == "report_learning_feedback"`, extract arguments, sanitize `original`, and call `c.callbacks.OnLearningFeedback`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd backend && go test ./internal/gemini -v`  
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add backend/internal/gemini/client.go backend/internal/gemini/client_test.go
git commit -m "feat(backend): implement report_learning_feedback tool in Gemini Live client"
```

---

### Task 4: Session Routing to Client WebSocket (`backend/internal/session/session.go`)

**Files:**
- Modify: `backend/internal/session/session.go:250-360`
- Create: `backend/internal/session/session_test.go`

**Interfaces:**
- Consumes: `gemini.ClientCallbacks.OnLearningFeedback`
- Produces: Sends `gemini.ServerMessage{Type: "learning_feedback", Correction: &gemini.CorrectionDetail{Original, Replacement}, Feedback: feedback}` over `clientConn`.

- [ ] **Step 1: Write the failing test for session learning feedback forwarding**

```go
// backend/internal/session/session_test.go
package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

func TestSessionForwardsLearningFeedback(t *testing.T) {
	// Create mock client WebSocket server
	upgrader := websocket.Upgrader{}
	receivedMsgs := make(chan gemini.ServerMessage, 5)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("Failed upgrade: %v", err)
		}
		defer conn.Close()

		for {
			_, msgBytes, err := conn.ReadMessage()
			if err != nil {
				break
			}
			var sm gemini.ServerMessage
			if err := json.Unmarshal(msgBytes, &sm); err == nil {
				receivedMsgs <- sm
			}
		}
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial test ws: %v", err)
	}
	defer clientConn.Close()

	sess := NewSession(clientConn, &config.Config{}, "English", "Intermediate", "Aoede", "Kai", "")
	
	// Simulate learning feedback callback
	sess.handleLearningFeedback("go", "went", "Try 'went' for past actions", "grammar")

	select {
	case msg := <-receivedMsgs:
		if msg.Type != "learning_feedback" {
			t.Errorf("Expected type learning_feedback, got %s", msg.Type)
		}
		if msg.Correction == nil || msg.Correction.Original != "go" || msg.Correction.Replacement != "went" {
			t.Errorf("Unexpected correction: %+v", msg.Correction)
		}
		if msg.Feedback != "Try 'went' for past actions" {
			t.Errorf("Unexpected feedback: %s", msg.Feedback)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("Timed out waiting for forwarded learning_feedback message")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd backend && go test ./internal/session -v`  
Expected: FAIL (`handleLearningFeedback` not defined)

- [ ] **Step 3: Implement `handleLearningFeedback` and wire callback in `session.go`**

1. Implement `handleLearningFeedback(original, replacement, feedback, category string)` on `*Session` to send `ServerMessage{Type: "learning_feedback", Correction: &gemini.CorrectionDetail{Original: original, Replacement: replacement}, Feedback: feedback}` via `s.sendClientMessage`.
2. In `callbacks` creation in `session.go`, wire `OnLearningFeedback: s.handleLearningFeedback`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd backend && go test ./internal/session -v`  
Expected: PASS

- [ ] **Step 5: Run all backend tests**

Run: `cd backend && go test ./... -v`  
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add backend/internal/session/session.go backend/internal/session/session_test.go
git commit -m "feat(backend): route learning feedback events to client WebSocket"
```

---

### Task 5: Frontend Reducer & UI Integration (`useLiveSession.ts`)

**Files:**
- Modify: `app/composables/useLiveSession.ts:1-270`
- Create: `tests/learning-feedback-reducer.test.mjs`

**Interfaces:**
- Consumes: Incoming WebSocket message with `type: "learning_feedback"`
- Produces:
  - Updates `messages.findLast(m => m.role === 'user')` with `correction: { original, replacement }` and `feedback`.
  - Unhides `hidden: true` voice capture if feedback arrives.
  - Retires mock placeholder messages in `INITIAL_CONVERSATION_MESSAGES` so live sessions start pristine.

- [ ] **Step 1: Write the failing test for learning feedback reducer**

```javascript
// tests/learning-feedback-reducer.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('useLiveSession handles learning_feedback message type', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')

  assert.match(
    code,
    /case\s+['"]learning_feedback['"]:/,
    'useLiveSession must handle learning_feedback message type'
  )

  // Must attach to the latest user message
  assert.match(
    code,
    /role\s*===\s*['"]user['"]/,
    'Reducer must locate the latest user bubble'
  )

  // Must unhide voice bubble if hidden
  assert.match(
    code,
    /hidden\s*=\s*false/,
    'Reducer must unhide hidden voice capture when feedback arrives'
  )
})

test('INITIAL_CONVERSATION_MESSAGES does not present mock chat during live conversation', () => {
  const code = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  // Initial messages ref must start empty or be cleared upon session start
  assert.match(
    code,
    /const messages = ref<ChatMsg\[\]>\(\[\]\)/,
    'messages ref must start empty'
  )
})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `node tests/learning-feedback-reducer.test.mjs`  
Expected: FAIL (`case 'learning_feedback'` not handled)

- [ ] **Step 3: Implement `learning_feedback` handler in `useLiveSession.ts`**

1. In the WebSocket `onmessage` switch statement, add `case 'learning_feedback':`:
   - Locate the most recent user turn:
     ```typescript
     let target: ChatMsg | undefined
     for (let i = messages.value.length - 1; i >= 0; i--) {
       if (messages.value[i].role === 'user') {
         target = messages.value[i]
         break
       }
     }
     ```
   - If `target` found and `msg.correction` exists:
     ```typescript
     target.correction = {
       original: msg.correction.original,
       replacement: msg.correction.replacement,
     }
     target.feedback = msg.feedback || ''
     if (target.hidden) {
       target.hidden = false
     }
     ```
2. Set `const messages = ref<ChatMsg[]>([])` to ensure a clean welcome state.

- [ ] **Step 4: Run test to verify it passes**

Run: `node tests/learning-feedback-reducer.test.mjs`  
Expected: PASS

- [ ] **Step 5: Run all frontend tests to ensure no regressions**

Run: `node tests/live-session-reducer.test.mjs && node tests/settings-language-removal.test.mjs`  
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add app/composables/useLiveSession.ts tests/learning-feedback-reducer.test.mjs
git commit -m "feat(chat): implement learning_feedback reducer with voice capture unhiding"
```

---

### Task 6: Full Verification & Build Validation

**Files:** None (verification across all touched files)

**Interfaces:** Entire frontend and backend test suites

- [ ] **Step 1: Run all Go unit tests**

Run: `cd backend && go test ./... -v`  
Expected: All tests pass with zero failures.

- [ ] **Step 2: Build the Go backend binary**

Run: `cd backend && go build -o bin/server cmd/server/main.go`  
Expected: Binary compiles cleanly without syntax errors or warnings.

- [ ] **Step 3: Run all Node test suites**

Run: `node --test tests/*.test.mjs`  
Expected: All test suites pass.

- [ ] **Step 4: Run Nuxt build verification**

Run: `npm run build`  
Expected: Nuxt 3 builds successfully (`.output/` generated).

- [ ] **Step 5: Commit any final test harness polish if needed**

```bash
git status
```

