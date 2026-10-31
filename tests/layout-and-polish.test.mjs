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

