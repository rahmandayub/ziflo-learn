# Design Specification: Minimalist Flat UI for Listening & AI Streaming

**Date:** 2026-10-29  
**Status:** Approved (Approach 1: Monochromatic Flat Studio)  
**Target:** Clean overhaul of the listening phase and AI streaming animation in Innatul.

---

## 1. Intent & Context
The current conversational interface relies on generic placeholder artifacts:
1. `🎤 Voice message…` string injected while user audio is captured.
2. Trailing three-dot animated pulsers (`•••`) appended directly to active text strings (`"free time? •••"`).

These introduce visual clutter and look like generic "AI slop". The user requires a minimalist, flat design inspired by high-craft developer tools (Linear, iA Writer).

---

## 2. Goals & Anti-Goals
* **Goals:**
  * Eliminate the emoji placeholder (`🎤 Voice message…`) completely.
  * Eliminate the trailing pulsating three dots (`•••`) in both user and AI message bubbles.
  * Provide a flat, crisp visual for the user listening state: a 4-bar flat volume indicator or clean typography while speaking, seamlessly replaced by speech transcription when available.
  * Provide a flat, subtle streaming indicator for Kai: a clean, minimal text caret (`|` block) that blinks at the insertion point during speech generation and vanishes when generation completes.
  * Ensure full responsiveness, smooth transitions, and adherence to existing reactive audio volume state.
* **Non-Goals:**
  * Rewriting backend WebSocket or Gemini 3.8 Live session protocols.
  * Adding heavyweight waveform visualization libraries (keep vanilla Tailwind + Vue 3).
* **Anti-Goals:**
  * No emojis in placeholder text.
  * No fake pulsating dots glued to punctuation marks.
  * No gradient or skeuomorphic bubble ornaments.

---

## 3. Approaches Considered
* **Approach 1: Monochromatic Flat Studio (Selected & Approved)**
  * User bubble: Flat 4-bar minimalist audio meter (`w-0.5` flat bars) reacting to volume while speaking; replaced by recognized text upon arrival.
  * AI bubble: Clean text with a minimalist flat cursor (`w-1 h-3.5 bg-slate-400 inline-block align-middle ml-1 animate-pulse`) at the stream front; vanishes on turn completion.
  * *Rationale:* Immediate clarity on streaming progress without visual noise.
* **Approach 2: Pure Typography with Global State**
  * Bubble withheld until transcription; no inline cursor at all; flat status in header.
  * *Rationale Rejected:* Leaves users uncertain whether words are currently arriving in long AI turns.

---

## 4. Implementation Details

### 4.1 Composable Updates (`app/composables/useLiveSession.ts`)
1. Extend `ChatMsg` interface:
   ```ts
   export type ChatMsg = {
     id: number
     role: 'kai' | 'user' | 'system'
     text: string
     streaming: boolean
     isVoice?: boolean
   }
   ```
2. Replace `VOICE_PLACEHOLDER = '🎤 Voice message…'` with an empty or clean identifier (e.g. `isVoice: true`, `text: ''`).
3. Update `ensureUserPlaceholder`:
   - When PTT or open-mic captures audio, create a user bubble with `isVoice: true, text: '', streaming: true`.
4. Update `appendChatMessage`:
   - If user transcription arrives, update `text` and keep `streaming: true` until `turn_complete`.

### 4.2 Template Overhaul (`app/components/chat/ChatStream.vue`)
1. **User Bubble:**
   - Remove `<span v-if="msg.streaming" ...>` containing the three dots.
   - If `msg.isVoice && !msg.text`: Render a clean flat 4-bar audio meter:
     ```html
     <div class="flex items-center space-x-1 py-1" aria-label="Listening">
       <span class="w-1 h-3 bg-blue-600 rounded-xs animate-pulse"></span>
       <span class="w-1 h-4 bg-blue-600 rounded-xs animate-pulse [animation-delay:150ms]"></span>
       <span class="w-1 h-2 bg-blue-600 rounded-xs animate-pulse [animation-delay:300ms]"></span>
       <span class="w-1 h-3.5 bg-blue-600 rounded-xs animate-pulse [animation-delay:75ms]"></span>
     </div>
     ```
   - If `msg.text` is present: Display the clean text. If `msg.streaming` is still true, show a flat minimal cursor.
2. **AI Bubble (`msg.role !== 'user'`):**
   - Remove inline text cursor completely to ensure 100% clean, uninterrupted typography.
   - Apply active bubble container effect while streaming:
     ```html
     <div
       class="bg-white text-slate-800 px-4 py-3 rounded-2xl rounded-tl-sm max-w-[85%] sm:max-w-[70%] text-sm leading-relaxed shadow-sm border transition-all duration-300 break-words"
       :class="msg.streaming ? 'border-teal-400/80 ring-2 ring-teal-500/10' : 'border-slate-200/60'"
     >
       {{ msg.text }}
     </div>
     ```
   - When turn finishes, it smoothly transitions back to resting neutral border (`border-slate-200/60`).
3. **Connecting / Empty State:**
   - Clean up the connecting skeleton in `ChatStream.vue` to use a flat bar skeleton rather than pulsating dots.

