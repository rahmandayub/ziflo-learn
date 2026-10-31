// tests/desktop-side-panel.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('DesktopSidePanel links corrections to bubbles with messageId and removes strikethrough', () => {
  const content = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

  // Links to source message
  assert.match(
    content,
    /scrollToMessage|msg\.id/,
    'DesktopSidePanel must link correction items to source bubble by message id'
  )

  // Removes strikethrough from panel items (bubble is primary place for strikethrough)
  assert.doesNotMatch(
    content,
    /<span\s+class="[^"]*line-through[^"]*">\s*\{\{\s*msg\.correction\?\.original\s*\}\}\s*<\/span>/,
    'DesktopSidePanel must remove strikethrough from panel items'
  )

  // Shows category badge or label
  assert.match(
    content,
    /category|cat/,
    'DesktopSidePanel items must include category information'
  )

  // "Why?" expands example pair
  assert.match(
    content,
    /Why\?/,
    'DesktopSidePanel must offer "Why?" button to expand example pair'
  )
})

test('DesktopSidePanel bookmark button has aria-pressed and syncs state', () => {
  const content = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

  assert.match(
    content,
    /aria-pressed/,
    'Bookmark button must have aria-pressed attribute'
  )

  assert.match(
    content,
    /useSavedCorrections/,
    'Must use useSavedCorrections for synchronized bookmark state'
  )
})

test('DesktopSidePanel header has clear collapse control with aria-expanded and tab badge', () => {
  const content = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

  assert.match(
    content,
    /aria-expanded/,
    'Collapse button must have aria-expanded attribute'
  )

  assert.match(
    content,
    /Hide notes|Collapse/,
    'Header must provide clear hide/collapse label or tooltip'
  )

  assert.match(
    content,
    /sessionCorrections\.length/,
    'Collapsed view must display correction count badge'
  )
})

test('DesktopSidePanel provides dismissible and contextual speaking tips', () => {
  const content = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

  assert.match(
    content,
    /dismissTip|dismissedTip|tipDismissed/,
    'Speaking tip must be dismissible'
  )

  assert.match(
    content,
    /contextualTip|speakingTip/,
    'Speaking tip must be dynamic/contextual'
  )
})

