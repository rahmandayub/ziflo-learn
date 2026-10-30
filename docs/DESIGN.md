# Ziflo Design System

A shared visual and interaction specification for the **Welcome** and **Conversation** views of Ziflo, a voice-first language-practice app built around the AI conversation partner, Kai.

The interface should feel **warm, conversational, calm, and ready to speak**. It is not a SaaS dashboard and should not resemble a conventional messaging app. Speech is the primary action; text is supporting context for learning.

## 1. Design principles

1. **Voice-first, not chat-first.** The microphone is the primary action in a conversation. Do not introduce a large composer, prominent text field, mode tabs, or competing call-to-action buttons.
2. **Warm restraint.** Use an ivory canvas, ink typography, quiet borders, and only a few soft coral and yellow accents. Avoid gradients and decorative effects across the whole interface; keep glows localized to Kai and the active microphone.
3. **Human and encouraging.** Kai's illustration, rounded shapes, friendly copy, and gentle correction feedback should make practice feel low-pressure.
4. **Editorial typography.** Use a distinctive serif for prominent prompts and spoken dialogue, paired with a clean sans-serif for controls, labels, and utility text.
5. **Flat, crisp UI.** Prefer solid surfaces, subtle outlines, and clear spacing over layered cards, heavy shadows, glass effects, or generic dashboard patterns.
6. **One consistent product.** The logo, Kai avatar, palette, typography, and rounded geometry must remain consistent between the welcome and conversation screens.

## 2. Design tokens

Use these as the default implementation tokens. Minor optical adjustments are acceptable to match the supplied visual references, but do not add new accent colors without a clear need.

### Color

| Token | Value | Usage |
|---|---|---|
| `canvas` | `#FAF7F2` | Primary app background; warm off-white, not pure white |
| `surface` | `#FFFFFF` | User transcript bubbles and light control surfaces |
| `surface-soft` | `#F4F0ED` | Kai message bubbles and subtly differentiated neutral surfaces |
| `ink` | `#14213D` | Main text, headings, icons, and brand wordmark |
| `ink-muted` | `#727B91` | Secondary labels and helper copy |
| `border` | `#E2DEDA` | Quiet outlines, separators, and outlined controls |
| `coral` | `#FF654A` | Primary microphone, status dot, correction mark, and brand mark |
| `coral-soft` | `#FFF0EB` | Optional restrained tint around active voice elements |
| `yellow` | `#FFE58A` | Learning feedback chip and the highlighted “Surprise me” starter |
| `yellow-soft` | `#FFF3C7` | Softer yellow chip fill when the stronger yellow feels too prominent |
| `correction-muted` | `#9C9693` | Superseded transcript text such as `go` |
| `white` | `#FFFFFF` | Pure white surfaces and icons where needed |

**Accent discipline:** coral is an accent, not a general-purpose highlight. Keep it concentrated on voice activity, the status dot, correction annotation, and existing brand artwork. The supplied logo and Kai illustration naturally include coral and are allowed to retain it. Use yellow only for learning feedback and the selected/highlighted starter. Do not color ordinary links, paragraphs, or unrelated icons coral.

### Typography

Use available fonts that preserve the contrast in the reference: an expressive serif for the primary greeting and Kai's spoken dialogue, and a clear sans-serif for UI chrome. Load project-approved fonts if available; otherwise use these resilient stacks.

```css
:root {
  --font-display: "Georgia", "Iowan Old Style", "Baskerville", serif;
  --font-ui: Inter, ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif;
}
```

| Role | Desktop guidance | Font | Weight / behavior |
|---|---|---|---|
| Welcome headline | 56–68 px, line-height 1.0–1.08 | Display serif | Bold; centered, two lines at the reference width |
| Kai conversation text | 28–34 px, line-height 1.25–1.4 | Display serif | Medium/semibold; readable as spoken dialogue |
| User transcript | 27–32 px, line-height 1.3–1.45 | Display serif | Medium; correction remains legible inline |
| Brand wordmark | 32–36 px | UI sans | Bold |
| Button / chip label | 18–22 px | UI sans | Medium/semibold |
| Status / helper text | 16–19 px | UI sans | Regular; use `ink-muted` |
| Small icon-only control | 20–24 px icon | UI sans / icon set | Simple outlined icon, no decorative fill |

Scale type down fluidly on smaller screens while keeping spoken dialogue comfortably readable. Do not use all-caps headings or overly tight letter spacing.

### Spacing and shape

Base spacing unit: **4 px**. Prefer increments of 4 or 8 px.

| Token | Value | Typical use |
|---|---:|---|
| `space-1` | 4 px | Icon-to-label micro-gap |
| `space-2` | 8 px | Tight internal spacing |
| `space-3` | 12 px | Small chip padding/gaps |
| `space-4` | 16 px | Standard component gap |
| `space-6` | 24 px | Bubble padding / grouped controls |
| `space-8` | 32 px | Section spacing |
| `space-12` | 48 px | Large separation between conversation groups |
| `space-16` | 64 px | Major section separation |

- Main buttons and starter chips: fully rounded / pill-shaped.
- Message bubbles: 28–36 px radius, with a subtle directional tail only if it remains visually quiet.
- Circular controls: perfect circles with simple centered icons.
- Borders: 1–1.5 px, low contrast. Avoid thick outlines.
- Shadows: generally none. Use a very soft, localized coral glow behind Kai on Welcome and around the active mic on Conversation; never apply generic elevation to every surface.

## 3. Shared brand elements

### Ziflo logo

- Place the coral speech-bubble “Z” mark beside the dark ink `Ziflo` wordmark.
- Keep its proportions and visual weight consistent on both screens.
- On desktop, use a mark roughly 52–60 px tall and a wordmark around 32–36 px.
- Do not redraw the mark with a generic chat icon or change the letterform.

### Kai avatar

- Use the same friendly illustrated character with dark tousled hair, a warm face, and coral/orange headphones from the supplied welcome screen.
- Never substitute a photo, emoji, unrelated generated character, or generic initials avatar.
- Welcome: large hero avatar, approximately 250–320 px across depending on viewport; soft coral halo/rings can sit behind it.
- Conversation header: approximately 40 px.
- Beside Kai's individual messages: approximately 64–80 px in the desktop reference; scale down proportionally on smaller viewports.
- Keep the illustration crisp and avoid adding new avatar treatments between messages.

### Icons

Use a consistent lightweight outlined icon set (Lucide-style is appropriate). Icons should be simple, legible, and optically centered. Avoid mixing filled, outlined, and emoji-style icons except for the intentionally friendly emoji illustrations in the Welcome starter chips and lightbulb feedback chip.

## 4. Welcome view

### Purpose

The Welcome view should invite the user into a spoken conversation with Kai immediately. It is a friendly launch point, not a form or dashboard.

### Desktop composition

- Target canvas: **16:9**, reference design prepared for **2560 × 1440 px**.
- Fill the viewport with `canvas`.
- Keep the Ziflo logo in the upper-left corner with generous 40–56 px outer margins.
- Place a small circular outlined settings button in the upper-right corner. It should remain secondary.
- Center the hero content horizontally. The main composition should feel balanced within a column of roughly 900–1100 px.
- Place Kai above the headline, framed by delicate concentric circles and a very subtle coral glow.
- Overlay or tuck a white pill reading **“Tap Kai to start”** near the lower edge of the avatar; include the coral microphone icon.
- Follow with the exact primary prompt:

  **Hey, I'm Kai.**  
  **What do you want to talk about?**

- Show six compact conversation starter chips in a centered two-row grid. Use outlined neutral chips, with only **“Surprise me”** highlighted in soft yellow.
- Place the current practice language and level, **“English · Intermediate”**, beneath the starter grid, with the small edit/pencil icon.
- Preserve substantial breathing room around the hero. Do not add a dashboard navigation, stats, recent sessions, or extra explanatory sections.

### Starter chips

Keep these labels and emoji exactly as written in the reference:

- `☕ Order coffee`
- `💼 Job interview`
- `🌴 Weekend story`
- `💡 Light debate`
- `✈️ Travel plans`
- `🎲 Surprise me`

### Welcome interactions

- Clicking/tapping Kai or the “Tap Kai to start” pill begins the voice conversation.
- Selecting a starter begins a conversation using that topic.
- Selecting “Surprise me” chooses a topic without asking the user to configure one.
- The language/level row opens its relevant settings; keep it understated.
- The gear opens settings without visually competing with the main action.

## 5. Conversation view

### Purpose

The Conversation view is a live spoken practice session. Transcribed text and correction notes provide learning context, but the voice interaction remains the center of gravity.

### Desktop composition

- Target canvas: **16:9**, reference design prepared for **2560 × 1440 px**.
- Use the same `canvas` background and subdued ink/cream palette as Welcome.
- Keep the main conversation content centered. Aim for a readable column around **860 px** wide, expanding slightly only when needed for long transcript lines. Do not stretch the message bubbles across the full viewport.
- Use a slim top bar with a quiet bottom divider. The conversation should not resemble a dashboard toolbar.
- Maintain generous vertical spacing between the conversation messages and the bottom voice controls.
- Keep the microphone region visually distinct through whitespace, not a large card or control panel.

### Header

- Left/center identity cluster: Kai avatar (40 px), `Kai`, coral status dot, and `Listening`.
- Right: soft coral outlined `End` button and a small `...` menu button.
- Do **not** show Reset, Focus, extra toolbar actions, a large title, or a navigation rail.
- The End action should be visually clear but secondary to the microphone; use a thin coral outline and a very pale or transparent fill.
- Keep the status text muted. Coral belongs on the small status dot, not the entire status label.

### Message sequence and bubble rules

The initial conversation state contains exactly these three utterances, in order:

1. **Kai, left aligned** — cream-gray bubble, Kai avatar alongside it:  
   `Nice! So, what did you do yesterday?`
2. **User, right aligned** — white bubble with a thin `border` outline, containing the transcript and correction annotation:  
   `Yesterday I go to the market with my friend.`
3. **Kai, left aligned** — cream-gray bubble, Kai avatar alongside it:  
   `Oh, fun! What did you buy there?`

Bubble styling:

- Kai bubbles use `surface-soft`, no heavy shadow, and comfortable internal padding (roughly 24–32 px).
- User transcript bubbles use `surface`, a thin quiet border, and the same generous radius. Keep the user bubble on the right and do not add a separate user avatar unless a later product requirement calls for one.
- Dialogue uses the display serif so spoken conversation carries the visual personality of the Welcome headline.
- Keep Kai bubbles to the utterance alone: no speaker/replay control inside or beside them. Audio replays automatically in the live session, and a control that only appears after an utterance ends reads as a layout shift.
- Do not add message timestamps, read receipts, delivery ticks, reactions, attachment previews, or unnecessary chat metadata.

### Inline correction and feedback

For the transcript `Yesterday I go to the market with my friend.`:

- Render `go` in `correction-muted` with a strikethrough.
- Place the corrected word **`went`** in coral just above the crossed-out word, like a compact handwritten/annotation mark. Include a small coral pointer/arrow toward the word being corrected.
- Preserve the sentence's original order and punctuation. Do not replace the transcript silently with a fully corrected sentence; the learning point is the visible comparison.
- Beneath the user bubble, show one soft-yellow feedback chip with a lightbulb icon, the exact text **`Try 'went' for past actions`**, and a tiny check mark at the end.
- The chip should feel like supportive feedback, not an error alert. Do not add scores, grades, warning red, or long explanations.
- Ensure the coral `went` annotation is readable and does not collide with the line above it or clip at narrower widths.

### Bottom voice controls

These are the only primary controls in the lower conversation area:

- Center: a large coral circular microphone button, approximately **88 px** across in the source design; scale carefully with viewport size.
- Around the mic: subtle coral waveform bars of varied height and a faint circular ring to suggest active listening/speaking. Waveform bars are decorative state feedback, not a separate control.
- Directly below: exact helper text **`Hold Space or tap to talk`** in muted sans-serif.
- Far left: small icon-only keyboard button for switching to typing.
- Far right: small icon-only gear button for conversation settings.
- Do not show toggles, mode tabs, an “Interrupt tutor” panel, a large text input, a duplicate stop button, or additional controls beneath the mic.

The keyboard mode may reveal a separate text-entry state after the user explicitly selects it. Keep that alternate state out of the default voice-first screen; switching back to voice should restore the uncluttered layout.

### Interaction states

- **Ready/listening:** coral status dot; mic remains the dominant action; waveform can be subtle.
- **User speaking / recording:** mic clearly indicates the active state and waveform responds to audio input. Do not rely on waveform alone; expose a programmatic state label for assistive technology.
- **Processing:** preserve layout and avoid flashing/loading overlays. Use a restrained progress treatment near the mic or status only if necessary.
- **Kai speaking:** show the restrained Kai skeleton/progress bubble until the transcript streams in; the transcript itself is the feedback for the utterance. Do not add a speaker/replay action to the latest bubble, and do not use the user's mic waveform to imply that Kai is speaking.
- **Correction available:** the corrected word and yellow chip remain visually tied to the user's transcript.
- **Ended session:** leave the conversation using the End action and handle the next destination deliberately; do not add a large destructive confirmation by default unless ending would lose important unsaved work.

## 6. Responsive behavior

The supplied references are desktop 16:9 designs. Preserve the same hierarchy on smaller screens rather than shrinking the desktop layout uniformly.

- **Large desktop (≥ 1440 px):** retain generous margins; conversation content stays around 860 px wide; top bar can span a wider shell, with content aligned cleanly to the central conversation region.
- **Laptop / small desktop (1024–1439 px):** reduce outer spacing; preserve readable bubble width and the gap between the final message and mic controls.
- **Tablet (768–1023 px):** make the column fluid with 24–32 px side padding. Reduce avatar sizes and bubble padding, not text contrast.
- **Mobile (< 768 px):** use 16–20 px outer padding, smaller but still touch-friendly icon controls, fluid bubbles, and a fixed safe-area-aware voice-control region. Avoid horizontal scrolling. Allow the correction annotation to reposition above the relevant word when line wrapping changes.
- Welcome starter chips should wrap into fewer columns as needed. On narrow screens, the two rows may become a compact vertical grid; do not let labels truncate.
- Respect device safe areas and keep the microphone away from the bottom gesture area.

## 7. Accessibility and usability

- Maintain at least WCAG AA contrast for body text and controls. Muted copy must remain readable on the ivory background.
- Icon-only buttons need accessible names: `Open menu`, `Switch to typing`, and `Conversation settings` as appropriate. The mic needs an explicit accessible name and state.
- Make keyboard access first-class. `Space` may activate/hold the mic only when focus is not inside a text-entry control and must not trigger unintended page scrolling. Provide a reliable tap/click alternative.
- Use visible keyboard focus states. Keep them subtle but clearly discernible; do not remove outlines without replacement.
- Do not encode recording, correction, or session state using color alone. Pair color with shape, text, or accessible state information.
- Respect `prefers-reduced-motion`: reduce or disable pulsing rings and waveform animation while preserving a clear static active indicator.
- Maintain comfortable touch targets (ideally 44 × 44 px or larger), even where the visual icon itself is small.
- Ensure the correction is understandable to screen readers, e.g. announce `go` as the original word and `went` as the suggested correction, rather than relying on strikethrough alone.

## 8. Motion and feedback

- Use short, calm transitions (approximately 140–220 ms) for hover, focus, and state changes.
- Welcome's halo may have a very subtle ambient motion, but it must never feel like a loading screen.
- Active voice waveform may react to microphone input with restrained height changes. Do not create aggressive equalizer animations or continuous bouncing when no audio is present.
- Hover states should shift border or surface tone slightly; do not scale buttons dramatically.
- Feedback should feel immediate and gentle. Avoid confetti, harsh shake animations, alarm-red error states, or gamification unrelated to the current utterance.

## 9. Implementation guardrails

**Do**
- Reuse shared color, typography, spacing, radius, avatar, and button tokens across both views.
- Treat Kai's illustrated avatar and the Ziflo logo as approved brand assets.
- Keep the transcript correction inline and clearly associated with the original word.
- Make the microphone the strongest actionable element on the Conversation view.
- Preserve whitespace; reduce visual noise before reducing legibility.

**Do not**
- Turn either screen into a generic SaaS dashboard or conventional messenger UI.
- Add glassmorphism, heavy shadows, neon gradients, decorative cards around every section, or unnecessary dividers.
- Introduce unrelated accent colors or use coral on general body text.
- Add controls not listed in the screen specification to the default Conversation view.
- rewrite, paraphrase, or add copy to the supplied example utterances and labels in the reference state.

## 10. Reference copy checklist

Use this exact copy for the described initial states:

### Welcome
- `Tap Kai to start`
- `Hey, I'm Kai.`
- `What do you want to talk about?`
- `Order coffee`
- `Job interview`
- `Weekend story`
- `Light debate`
- `Travel plans`
- `Surprise me`
- `English · Intermediate`

### Conversation
- `Kai`
- `Listening`
- `End`
- `Nice! So, what did you do yesterday?`
- `Yesterday I go to the market with my friend.`
- Correction: `went`
- `Try 'went' for past actions`
- `Oh, fun! What did you buy there?`
- `Hold Space or tap to talk`

The reference copy above is intentionally limited to the elements shown. Do not add explanatory slogans or secondary labels to these initial screens.
