import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

test('Mobile UI/UX Fix Pass - Structural & Layout Verification', async (t) => {
  const topNav = readFileSync('app/components/chat/TopNav.vue', 'utf8')
  const chatStream = readFileSync('app/components/chat/ChatStream.vue', 'utf8')
  const helpBar = readFileSync('app/components/chat/HelpSuggestionsBar.vue', 'utf8')
  const inputBar = readFileSync('app/components/chat/InputBar.vue', 'utf8')
  const sessionReducer = readFileSync('app/composables/useLiveSession.ts', 'utf8')
  const geminiClient = readFileSync('backend/internal/gemini/client.go', 'utf8')

  await t.test('Priority 1: Header 2-Zone Layout & Safe Area', () => {
    // Hidden wordmark on mobile
    assert.match(topNav, /hidden\s+md:flex/, 'Wordmark must be hidden on mobile < 768px')
    // Safe-area inset top
    assert.match(topNav, /safe-area-inset-top/, 'TopNav must support safe-area-inset-top')
    // Status text truncation & ellipsis
    assert.match(topNav, /min-w-0/, 'Status container must have min-w-0 to allow truncation')
    assert.match(topNav, /truncate/, 'Status label must have truncate class')
    // Bookmark button with 44px hit area (w-11 h-11 = 44px) and badge
    assert.match(topNav, /w-11\s+h-11/, 'Saved bookmark button must meet 44x44px target (w-11 h-11)')
    assert.match(topNav, /savedBadgeText/, 'Badge must be computed dynamically')
  })

  await t.test('Priority 2: Integrated Grammar Tip & Accordion', () => {
    // Nested inside user bubble
    assert.match(chatStream, /tip-exp-/, 'Tip must have expandable details nested in bubble')
    // Action buttons with 44px hit targets
    assert.match(chatStream, /min-h-\[44px\]/, 'Tip action buttons must have min-h-[44px]')
    // Accordion aria-expanded
    assert.match(chatStream, /:aria-expanded="expandedTips\[msg\.id\]/, 'Why button must set aria-expanded')
  })

  await t.test('Priority 3: Full Transcript Preservation & Pedagogical Rules', () => {
    // Reducer preserves streaming chunks for user turn
    assert.match(sessionReducer, /last\.streaming\s*\|\|\s*role\s*===\s*'user'/, 'User speech chunks must append to ongoing turn')
    // Gemini pedagogical prompt explicitly requires parts of speech for adjective/adverb
    assert.match(geminiClient, /adverb|adjective/, 'Prompt must mention part of speech distinction')
  })

  await t.test('Priority 4: Help Panel Layout, Stage Dots & Timer Extension', () => {
    // Max height bounded to 35vh
    assert.match(helpBar, /max-h-\[35vh\]/, 'Help panel must be constrained to max 35vh on mobile')
    // Stage indicator dots
    assert.match(helpBar, /rounded-full[\s\S]*stage/, 'Help panel must render stage dots')
    // ID/EN button
    assert.match(helpBar, /aria-pressed/, 'Language button must have aria-pressed')
    // Give me more time button
    assert.match(helpBar, /Give me more time/, 'Must have "Give me more time" button')
    assert.match(helpBar, /min-h-\[44px\]/, '"Give me more time" button must meet min 44px height')
  })

  await t.test('Priority 5: Visual Consistency, Safe-Area Bottom, & Touch Ergonomics', () => {
    // Safe area bottom inset
    assert.match(inputBar, /safe-area-inset-bottom/, 'InputBar must support safe-area-inset-bottom')
    // Touch detection
    assert.match(inputBar, /pointer:\s*coarse/, 'Must detect touch devices via pointer: coarse')
    assert.match(inputBar, /Tap to talk/, 'Must provide "Tap to talk" text')
    // Canonical bookmark SVG across components
    const canonicalPath = 'm19 21-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z'
    assert.ok(topNav.includes(canonicalPath), 'TopNav must use canonical bookmark path')
    assert.ok(chatStream.includes(canonicalPath), 'ChatStream must use canonical bookmark path')
  })
})
