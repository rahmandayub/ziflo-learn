# Design Specification: In-Band Grammar Correction & Learning Tips via Gemini Function Calling

**Date:** 2026-10-31  
**Status:** Ready for Approval (Approach 1: In-Band Tool Calling via Gemini Live API)  
**Target:** Turn static UI placeholders into a fully functional, context-aware grammar correction and learning tips engine inside Ziflo.

---

## 1. Intent & Context

The initial chat interface ([ChatStream.vue](file:///home/rahmandayub/Projects/ziflo/app/components/chat/ChatStream.vue#L147-L200)) contains UI components for:
1. **Inline Grammar Correction:** Strikethrough of an incorrect word/phrase in `text-correction-muted` with a floating coral replacement annotation and pointing arrow above it.
2. **Supportive Learning Tip Chip:** A pill container (`bg-yellow`) below the user message bubble: `💡 [feedback] ✓`.

Currently, these are demonstrated only via hardcoded mock data in `INITIAL_CONVERSATION_MESSAGES` in [useLiveSession.ts](file:///home/rahmandayub/Projects/ziflo/app/composables/useLiveSession.ts#L26-L50). This specification designs the end-to-end mechanism to generate these corrections and learning tips dynamically during live conversations using **Gemini Live Function Calling**.

---

## 2. Goals, Non-Goals, & Anti-Goals

### Goals
* **MVP Scope (English Only):** Focus exclusively on English language practice. All corrections and learning tips are generated in English. Remove the language selection dropdown from UI settings during this phase; target language is locked to English.
* **In-Band Tool Declaration:** Register `report_learning_feedback` as a tool declaration inside the Gemini Live API `SetupConfig`.
* **Zero Audio Block:** When Gemini invokes `report_learning_feedback`, the Go backend immediately replies with a minimal `toolResponse` (`{"status": "ok"}`) to unblock audio synthesis with lowest possible latency.
* **Context Isolation:** Keep the tool response payload minimal (`{"status": "ok"}`) and enforce system prompt negative constraints so tool invocations do not cause Kai to verbally recite corrections.
* **Seamless UI Enrichment:** Route the tool call payload through the Go session WebSocket to the browser, updating the active user message bubble with `correction` (`{ original, replacement }`) and `feedback` (`string`).
* **Level & Context Awareness:** Ensure grammar suggestions take into account conversational context (e.g. prior turns, topic) and the learner's declared level (`userLevel`).

### Non-Goals
* Non-English target languages (Japanese, Spanish, etc.) are explicitly out of scope for the MVP. The language selector in `SettingsPopover.vue` is removed for the MVP.
* Visual or design token changes to the existing coral annotation, arrow graphic, or yellow feedback chip in [ChatStream.vue](file:///home/rahmandayub/Projects/ziflo/app/components/chat/ChatStream.vue).
* Database persistence of corrections (corrections are stored in-memory in the active session history).
* Post-call grading or CEFR report cards (scope limited to live turn-by-turn feedback).

### Anti-Goals
* **No Verbal Interruptions:** Kai must NEVER read out the grammar correction or explain rules verbally during conversational speech. The verbal reply must remain a natural 1–2 sentence conversational turn.
* **No Empty Tool Calls:** The tool must not be called when the user makes no error.
* **No Broken Turn Audio:** An error or malformed parameter in tool calling must never crash or terminate the live WebSocket session.

---

## 3. Approaches Considered & Rationale

* **Approach 1: In-Band Tool Calling (Selected & Approved)**
  * Uses function declarations inside the Gemini Live API WebSocket session.
  * *Rationale:* The conversational model directly decides when a correction is warranted based on complete audio and dialogue context.
  * *Mitigations for Latency & Context Pollution:* Instant acknowledgment from the Go backend (`{"status": "ok"}`) to prevent round-trip stalls; strict negative constraints in `SystemInstruction` to prevent verbal leakage into spoken audio.

* **Approach 2: Asynchronous Out-of-Band Sidecar (Alternative)**
  * Decouples dialogue into a Fast Path (Live audio) and Deep Path (`gemini-2.5-flash` background worker over REST).
  * *Trade-off:* Eliminates all latency on speech, but requires running two separate model pipelines.

---

## 4. Technical Architecture & Protocols

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant FE as Frontend (useLiveSession / ChatStream)
    participant BE as Go Backend (Session)
    participant Gemini as Gemini Live API (Bidi WS)

    Note over BE,Gemini: Connection Setup with report_learning_feedback tool
    BE->>Gemini: BidiSetupMessage (tools: [report_learning_feedback])
    Gemini-->>BE: setupComplete

    User->>FE: Speaks or sends "Yesterday I go to market"
    FE->>BE: Audio bytes / text_chunk (Creates User Bubble #N)
    BE->>Gemini: RealtimeInput (audio / text)

    opt Error Detected in User Turn
        Gemini-->>BE: ToolCall: report_learning_feedback(original="go", replacement="went", feedback="Try 'went' for past actions")
        Note over BE,Gemini: Instant minimal ack to unblock audio synthesis
        BE->>Gemini: ToolResponse: { status: "ok" }
        BE-->>FE: ServerMessage: type="learning_feedback", messageId=N, correction={...}, feedback="..."
        FE->>User: Renders coral inline "went" + yellow tip chip
    end

    Gemini-->>BE: ServerContent (ModelTurn audio chunks + text transcript)
    BE-->>FE: ServerMessage: type="audio" + type="transcript" (Kai speaks naturally)
    FE->>User: Kai audio plays ("Oh fun! What did you buy?")
```

---

## 5. Detailed Component Specifications

### 5.1 Tool Declaration Schema (`backend/internal/gemini/types.go`)

Add tool calling structures to the Gemini Live Bidi protocol definitions:

```go
// Tool and FunctionDeclaration types for BidiSetupMessage
type Tool struct {
    FunctionDeclarations []FunctionDeclaration `json:"functionDeclarations"`
}

type FunctionDeclaration struct {
    Name        string                 `json:"name"`
    Description string                 `json:"description"`
    Parameters  *SchemaParameters      `json:"parameters,omitempty"`
}

type SchemaParameters struct {
    Type       string                      `json:"type"` // "OBJECT"
    Properties map[string]SchemaProperty  `json:"properties"`
    Required   []string                    `json:"required,omitempty"`
}

type SchemaProperty struct {
    Type        string   `json:"type"` // "STRING", "BOOLEAN", etc.
    Description string   `json:"description,omitempty"`
    Enum        []string `json:"enum,omitempty"`
}

// Inbound tool call from Gemini Live
type BidiToolCall struct {
    FunctionCalls []FunctionCall `json:"functionCalls"`
}

type FunctionCall struct {
    ID   string                 `json:"id"`
    Name string                 `json:"name"`
    Args map[string]interface{} `json:"args"`
}

// Outbound tool response to Gemini Live
type BidiToolResponseMessage struct {
    ToolResponse ToolResponse `json:"toolResponse"`
}

type ToolResponse struct {
    FunctionResponses []FunctionResponse `json:"functionResponses"`
}

type FunctionResponse struct {
    ID       string                 `json:"id"`
    Response map[string]interface{} `json:"response"`
}
```

Update `SetupConfig` to include:
```go
Tools []Tool `json:"tools,omitempty"`
```

Update `BidiServerResponse` to parse inbound tool calls:
```go
ToolCall *BidiToolCall `json:"toolCall,omitempty"`
```

### 5.2 Tool Definition & Prompt Rules (`backend/internal/gemini/client.go`)

1. **Tool Definition:**
   - **Name:** `report_learning_feedback`
   - **Description:** *"Call this tool when the learner makes an English grammatical error, awkward phrasing, or vocabulary mistake. Do not call this tool if the learner's message is correct."*
   - **Properties:**
     - `original` (string): Exact word or short phrase from the user's input with the error.
     - `replacement` (string): Natural, corrected English replacement word or phrase.
     - `feedback` (string): Concise, encouraging English tip (max 8 words, e.g. "Try 'went' for past actions").
     - `category` (string, enum: `["grammar", "vocabulary", "preposition", "tense"]`): Category of the correction.
   - **Required:** `["original", "replacement", "feedback"]`

2. **System Instruction Prompt Enhancements:**
   In `SendSetupWithResume`, append the following strict behavioral rules to `systemPrompt`:
   ```text
   Pedagogical Tool Rules (English Learning MVP):
   1. If the user makes a clear mistake in English suited to their level, invoke the `report_learning_feedback` tool.
   2. All feedback tips and replacement words must be in English.
   3. At most ONE correction per turn: Focus only on the single most critical or high-impact mistake in the utterance to avoid cognitive overload.
   4. CRITICAL: Never speak or explain the tool call verbally. Your spoken response must remain a warm, natural, 1 to 2 sentence conversational turn.
   5. Do NOT call `report_learning_feedback` if the user's utterance is correct, informal but natural, or just short affirmations (e.g. 'yes', 'ok').
   6. The `original` argument must match the exact word or phrase spoken/written by the user.
   ```

### 5.3 Go Backend Bidi Loop & Routing (`client.go` & `session.go`)

1. **In `client.go` `readLoop()`:**
   - Detect `resp.ToolCall != nil && len(resp.ToolCall.FunctionCalls) > 0`.
   - Iterate over `resp.ToolCall.FunctionCalls`:
     - If `fc.Name == "report_learning_feedback"`:
       - Parse `original`, `replacement`, `feedback`, and `category` from `fc.Args`.
       - Trigger `callbacks.OnLearningFeedback(original, replacement, feedback, category)`.
     - Construct immediate response:
       ```go
       fnResponses = append(fnResponses, FunctionResponse{
           ID: fc.ID,
           Response: map[string]interface{}{"status": "ok"},
       })
       ```
     - Send `BidiToolResponseMessage` immediately over `c.conn` with write lock protection.

2. **In `session.go`:**
   - On `OnLearningFeedback`:
     ```go
     s.sendClientMessage(gemini.ServerMessage{
         Type:       "learning_feedback",
         Correction: &gemini.CorrectionDetail{
             Original:    original,
             Replacement: replacement,
         },
         Feedback: feedback,
     })
     ```
   - Correlation relies on the natural turn-taking sequence: feedback always applies to the active, latest user turn on the client, eliminating brittle distributed ID synchronization.

### 5.4 Client WebSocket Message Format (`backend/internal/gemini/types.go`)

Update `ServerMessage`:
```go
type CorrectionDetail struct {
    Original    string `json:"original"`
    Replacement string `json:"replacement"`
}

type ServerMessage struct {
    Type       string            `json:"type"` // "status", "audio", "transcript", "learning_feedback", etc.
    Status     string            `json:"status,omitempty"`
    Message    string            `json:"message,omitempty"`
    Data       string            `json:"data,omitempty"`
    Speaker    string            `json:"speaker,omitempty"`
    MessageId  int               `json:"messageId,omitempty"`
    Correction *CorrectionDetail `json:"correction,omitempty"`
    Feedback   string            `json:"feedback,omitempty"`
}
```

### 5.5 Frontend Reducer (`app/composables/useLiveSession.ts`)

1. **Handling `learning_feedback`:**
   In WebSocket `onmessage`:
   ```typescript
   case 'learning_feedback': {
     // Correlation: attach directly to the most recent user turn
     let target: ChatMsg | undefined
     for (let i = messages.value.length - 1; i >= 0; i--) {
       if (messages.value[i].role === 'user') {
         target = messages.value[i]
         break
       }
     }
     if (target && msg.correction) {
       target.correction = {
         original: msg.correction.original,
         replacement: msg.correction.replacement,
       }
       target.feedback = msg.feedback || ''
       // If this was an untranscribed voice capture that was hidden, unhide it so the
       // "Voice note" bubble and its feedback chip are visible to the user.
       if (target.hidden) {
         target.hidden = false
       }
     }
     break
   }
   ```

2. **Clean Initial State:**
   - In `INITIAL_CONVERSATION_MESSAGES`, retire the static placeholder messages once live session connectivity starts, so live interactions begin with a pristine conversation.

---

## 6. What's Left to the Builder

* **Exact String Matching Tolerance:** If Gemini outputs punctuation attached to `original` (e.g. `"go."`), the builder should trim trailing punctuation before setting `original` so `splitCorrection`'s word boundary regex `\b(${escaped})\b` in `ChatStream.vue` matches cleanly.
* **Timeout / Error Handling on Tool Response:** Ensure sending `BidiToolResponseMessage` has a 3-second network write deadline so a slow socket does not hang the read loop.
* **Testing:**
  - Go unit test verifying JSON marshaling/unmarshaling of `BidiToolCall` and `BidiToolResponseMessage`.
  - Frontend reducer test in `tests/live-session-reducer.test.mjs` verifying that receiving `learning_feedback` updates `correction` and `feedback` on the correct user message.

