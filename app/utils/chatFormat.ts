/**
 * Formatting for Kai's chat bubbles.
 *
 * Kai's answer text arrives from the model, not from a speech transcript, so it
 * can carry light Markdown (`**bold**`, `*italic*`, numbered lists) and line
 * breaks. Rendering it as one escaped interpolation showed the markers raw and
 * collapsed every line into a paragraph. This parser keeps the text plain (no
 * HTML, so nothing to sanitise) and returns the structure the bubble renders.
 */

export type ChatInline = {
  text: string
  bold?: boolean
  italic?: boolean
}

export type ChatLine = {
  kind: 'paragraph' | 'bullet' | 'ordered' | 'blank'
  marker?: string
  inline: ChatInline[]
}

// Emphasis delimiters must hug their content (`*word*`, not `2 * 3 * 4`), so
// multiplication and loose asterisks in Kai's text stay literal.
const EMPHASIS = /(\*\*(?!\s)[^*\n]+(?<!\s)\*\*|__(?!\s)[^_\n]+(?<!\s)__|\*(?!\s)[^*\n]+(?<!\s)\*|_(?!\s)[^_\n]+(?<!\s)_)/g
const ORDERED = /^\s{0,3}(\d{1,2})[.)]\s+(.*)$/
const BULLET = /^\s{0,3}[-*•–]\s+(.*)$/
const HEADING = /^\s{0,3}#{1,6}\s+(.*)$/
const QUOTE = /^\s{0,3}>\s?(.*)$/

/** Split one line into plain, bold, and italic runs. Unpaired markers stay literal. */
export function parseInline(text: string): ChatInline[] {
  const out: ChatInline[] = []
  const push = (value: string, style?: { bold?: boolean; italic?: boolean }) => {
    if (!value) return
    out.push(style ? { text: value, ...style } : { text: value })
  }
  let lastIndex = 0
  for (const match of text.matchAll(EMPHASIS)) {
    const index = match.index ?? 0
    push(text.slice(lastIndex, index))
    const token = match[0]
    if (token.startsWith('**') || token.startsWith('__')) {
      push(token.slice(2, -2), { bold: true })
    } else {
      push(token.slice(1, -1), { italic: true })
    }
    lastIndex = index + token.length
  }
  push(text.slice(lastIndex))
  return out
}

/**
 * Convert one bubble's text into renderable lines. Blank lines survive as
 * spacers, list markers become their own column, and everything else is a
 * paragraph with inline emphasis resolved.
 */
export function formatChatText(text: string): ChatLine[] {
  const source = (text || '').replace(/\r\n?/g, '\n')
  const lines: ChatLine[] = []
  for (const raw of source.split('\n')) {
    const line = raw.trimEnd()
    if (!line.trim()) {
      // Collapse runs of blank lines into one spacer so bubbles keep a rhythm
      // without growing tall on stray newlines.
      const prev = lines[lines.length - 1]
      if (prev && prev.kind !== 'blank') {
        lines.push({ kind: 'blank', inline: [] })
      }
      continue
    }
    const ordered = ORDERED.exec(line)
    if (ordered) {
      lines.push({
        kind: 'ordered',
        marker: `${ordered[1] ?? ''}.`,
        inline: parseInline(ordered[2] ?? ''),
      })
      continue
    }
    const bullet = BULLET.exec(line)
    if (bullet) {
      lines.push({ kind: 'bullet', marker: '•', inline: parseInline(bullet[1] ?? '') })
      continue
    }
    const heading = HEADING.exec(line)
    if (heading) {
      lines.push({ kind: 'paragraph', inline: [{ text: heading[1] ?? '', bold: true }] })
      continue
    }
    const quote = QUOTE.exec(line)
    lines.push({ kind: 'paragraph', inline: parseInline(quote ? (quote[1] ?? '') : line) })
  }
  while (lines.length && lines[lines.length - 1]?.kind === 'blank') lines.pop()
  return lines
}
