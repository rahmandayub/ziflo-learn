// tests/layout-and-polish.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Nuxt DevTools is disabled in configuration', () => {
  const nuxtConfig = readFileSync('nuxt.config.ts', 'utf8')

  assert.match(
    nuxtConfig,
    /devtools:\s*\{\s*enabled:\s*false\s*\}/,
    'Nuxt DevTools must be disabled { enabled: false }'
  )
})

test('Chat layout provides full-width main container and centered chat column', () => {
  const chatPageContent = readFileSync('app/components/chat/ChatPage.vue', 'utf8')

  // Main container must not restrict width to max-w-5xl at the shell level, allowing side panel to dock to edge
  assert.doesNotMatch(
    chatPageContent,
    /<main[^>]*:class="[^"]*max-w-5xl mx-auto/,
    'Main shell must not constrain side panel inside max-w-5xl'
  )

  // Chat column is centered with mx-auto
  assert.match(
    chatPageContent,
    /mx-auto/,
    'Chat column must be centered in remaining space with mx-auto'
  )
})

test('DesktopSidePanel uses cream background tone matching palette', () => {
  const panelContent = readFileSync('app/components/chat/DesktopSidePanel.vue', 'utf8')

  assert.match(
    panelContent,
    /bg-canvas|bg-\[#FAF7F2\]/,
    'Desktop side panel must use cream palette tone instead of stark white'
  )
})

test('Mobile chat font size is 16px text-base and bubbles are responsive', () => {
  const chatStreamContent = readFileSync('app/components/chat/ChatStream.vue', 'utf8')

  assert.match(
    chatStreamContent,
    /text-base\s+sm:text-lg/,
    'ChatStream bubbles must use 16px text-base on mobile, scaling to sm:text-lg on desktop'
  )
})

test('Unified bookmark icon path is used across all bookmark buttons', () => {
  const files = [
    'app/components/chat/TopNav.vue',
    'app/components/chat/ChatStream.vue',
    'app/components/chat/DesktopSidePanel.vue',
    'app/components/chat/SavedCorrectionsDrawer.vue'
  ]
  const canonicalPath = 'm19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z'
  for (const f of files) {
    const content = readFileSync(f, 'utf8')
    assert.ok(
      content.includes(canonicalPath),
      `${f} must contain canonical bookmark path: ${canonicalPath}`
    )
  }
})

