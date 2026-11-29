# Mobile Live Notes Peek + Sheet Modal Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Di mobile (<xl), koreksi bisa diintip inline di bubble (collapsed default, `BETTER:` + link detail) dan sheet Live Notes jadi modal beneran dari bawah yang tidak tabrakan dengan panel Hint.

**Architecture:** Tiga perubahan <xl-only yang saling lepas: `ChatStream.vue` tambah peek inline pakai `correctedSegments` yang sudah ada; `ChatPage.vue` ubah sheet jadi modal (`inset-x-0 bottom-0`, backdrop, grabber, header sendiri) + auto-lipat hint saat sheet buka; `DesktopSidePanel.vue` tambah mode tanpa header sendiri saat di dalam sheet.

**Tech Stack:** Vue 3 SFC, Nuxt 4, Tailwind CSS, `node:test` static-content tests.

**Spec:** Approved short design in chat 2026-11-29 (Option A: intip di bubble + sheet modal); prior spec `docs/superpowers/specs/2026-10-31-mobile-ui-ux-fix-pass-design.md`.

## Global Constraints

- Desktop `>=xl` tidak berubah: panel kanan permanen `w-80 2xl:w-[340px]`, chat re-center, breakpoint `hidden xl:flex` / `xl:hidden` dipertahankan.
- Tidak ada perubahan backend, WebSocket protocol, atau prompt model.
- Reuse `splitFullCorrection()` dari `app/utils/analysisValidator.ts`; tidak ada dep baru.
- A11y dipertahankan: `aria-expanded`, `aria-label`, fokus ke kartu saat seek, ESC menutup sheet, target sentuh >=44px, kontras AA yang sudah dipin (`#a82a15` wavy, `text-[#B3301A]` chip).
- Safe-area dipertahankan: `env(safe-area-inset-bottom)` di footer, sheet pakai `dvh` + safe-area.
- Copy baru reuse key `t()` yang ada; tidak ada key i18n yang dihapus.

## Review Focus

- Hint expanded + sheet dibuka bersamaan menutupi mic — ekspektasi: sheet menang, hint melipat jadi pill di belakang backdrop.
- Peek dibuka lalu frame koreksi baru datang — ekspektasi: peek lama menutup atau pindah ke bubble terbaru, tidak dua-duanya terbuka.
- Kalimat `BETTER:` panjang di 360px — ekspektasi: wrap di dalam bubble, tidak overflow horizontal.
- Sheet dibuka lalu komponen unmount / route pindah — ekspektasi: `body overflow` dikembalikan, tidak scroll-lock bocor.
- Screen reader di bubble peek — ekspektasi: `BETTER` terbaca sekali, tidak dobel dengan `sr-only` correction summary yang sudah ada.

## File Structure

- `app/components/chat/ChatStream.vue` — pemilik peek inline (state + toggle + render `BETTER` + link detail). Satu-satunya tempat kalimat corrected dirender di luar panel.
- `app/components/chat/ChatPage.vue` — pemilik sheet modal (backdrop, grabber, header `Live Notes (n)` + X, scroll-lock, ESC/backdrop/swipe tutup, auto-lipat hint, trigger badge).
- `app/components/chat/DesktopSidePanel.vue` — tambah mode `hideHeader` untuk dipakai di dalam sheet (hindari header ganda).
- `tests/mobile-live-notes-peek.test.mjs` — test baru untuk perilaku ini (baru, tidak mengganggu file lama).
- `tests/correction-ux-split.test.mjs` — update secukupnya (bubble boleh render `correctedSegments` hanya di blok peek; sheet `55vh` -> `85dvh` + backdrop).

---

### Task 1: Peek inline di bubble chat

**Files:**
- Modify: `app/components/chat/ChatStream.vue`
- Create: `tests/mobile-live-notes-peek.test.mjs`
- Modify: `tests/correction-ux-split.test.mjs` (bagian larangan `correctedSegments` di bubble)

**Interfaces:**
- Consumes: `getCorrectionSegments(msg).correctedSegments` (sudah ada di file), `correctionCountLabel()`, `formatCategoryChip()`, event `seek-correction`.
- Produces: `expandedPeekId: Ref<number | null>`, `togglePeek(id: number): void`, `isPeekOpen(msg): boolean` — dipakai Task 2 lewat event `seek-correction` yang sudah ada (tidak ada prop baru antar komponen).

- [ ] **Step 1: Write the failing test (peek baru)**

  Buat `tests/mobile-live-notes-peek.test.mjs` dengan assertions ini (nama test persis):
```js
test('bubble peek shows BETTER inline, collapsed by default', () => {
  // asserts ChatStream.vue contains: expandedPeekId, togglePeek / isPeekOpen,
  // 'BETTER' label, correctedSegments dipakai di template, aria-expanded,
  // dan tombol/link 'Detail in Live Notes' yang emit seek-correction
})
test('bubble correction stays visible while hint panel is open', () => {
  // asserts shouldShowFeedback tidak lagi mengandung hintOpen / hint-open gate
})
```

- [ ] **Step 2: Run test to verify it fails**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs`
  Expected: FAIL (identifier `expandedPeekId` / `BETTER` belum ada di `ChatStream.vue`).

- [ ] **Step 3: Implement peek di `app/components/chat/ChatStream.vue`**

  Tambah `const expandedPeekId = ref<number | null>(null)`, `togglePeek(id)` (klik id sama -> tutup, id lain -> pindah, jadi maksimal satu terbuka), `isPeekOpen(msg)`. Di bawah chip koreksi, render blok peek hanya saat `isPeekOpen`: label `BETTER:` + `getCorrectionSegments(msg).correctedSegments` (reuse, dengan class highlight `font-bold text-emerald-900 bg-emerald-50` yang sama dengan panel) + tombol `Detail in Live Notes >` yang `emit('seek-correction', msg.id)`. Chip utama jadi toggle (`@click="togglePeek(msg.id)"`, `:aria-expanded="isPeekOpen(msg)"`) selain tetap bisa seek via tombol detail. Ubah `shouldShowFeedback` dari `!isRecording && !hintOpen` menjadi `!isRecording` saja (hint tidak lagi menyembunyikan koreksi). Auto-collapse: `watch` messages — saat id koreksi baru muncul, tutup peek lama (set ke null atau pindah ke terbaru hanya jika peek sedang terbuka).

- [ ] **Step 4: Run test to verify it passes**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs tests/correction-ux-split.test.mjs`
  Expected: file baru PASS; file lama boleh FAIL di assertion `doesNotMatch correctedSegments` (diperbaiki Task 1 Step 5).

- [ ] **Step 5: Update larangan lama di `tests/correction-ux-split.test.mjs`**

  Ubah test `'chat bubble shows the sentence and a chip...'` yang sekarang `assert.doesNotMatch(c, /correctedSegments/)` menjadi: bubble boleh memakai `correctedSegments` hanya di dalam blok peek (`isPeekOpen` / `expandedPeekId` / `BETTER`), dan tetap `doesNotMatch(/notes\.why/)` + `doesNotMatch(/getRule\(/)` (penjelasan tetap milik panel). Verifikasi: `node --test tests/correction-ux-split.test.mjs` PASS.

- [ ] **Step 6: Commit**

```bash
git add app/components/chat/ChatStream.vue tests/mobile-live-notes-peek.test.mjs tests/correction-ux-split.test.mjs
git commit -m "feat(notes): peek correction inline in chat bubble

Generated by Mistral Vibe.
Co-Authored-By: Mistral Vibe <vibe@mistral.ai>"
```

### Task 2: Sheet jadi modal beneran + damai dengan Hint

**Files:**
- Modify: `app/components/chat/ChatPage.vue`
- Test: `tests/mobile-live-notes-peek.test.mjs` (tambah 2 test)

**Interfaces:**
- Consumes: `dismissHelp` dari `useHelpSuggestions`, `showMobileNotes: Ref<boolean>`, `sessionCorrections`-setara untuk count (hitung dari `messages` yang sama dengan panel, atau terima count via event — pilih yang tidak menambah prop lintas komponen: hitung lokal di `ChatPage.vue`).
- Produces: `closeMobileNotes(): void`, backdrop + ESC + swipe-down menutup, `document.body.style.overflow` lock — dipakai Task 3 lewat prop `hideHeader` (Task 3), tidak ada API lain.

- [ ] **Step 1: Write the failing tests (sheet modal + hint melipat)**

```js
test('mobile notes sheet is a bottom modal with backdrop and grabber', () => {
  // asserts ChatPage.vue contains: 'inset-x-0 bottom-0', 'rounded-t-3xl',
  // 'max-h-[85dvh]', kata 'backdrop', kata 'grabber', header 'Live Notes (',
  // dan TIDAK lagi mengandung 'inset-x-3 bottom-28' / 'max-h-[55vh]' / bar Close bawah lama
})
test('opening the sheet folds the hint panel', () => {
  // asserts ChatPage.vue memanggil dismissHelp (atau isHelpVisible=false)
  // saat showMobileNotes dibuka
})
```

- [ ] **Step 2: Run tests to verify they fail**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs`
  Expected: FAIL pada 2 test baru (string modal/backdrop belum ada).

- [ ] **Step 3: Implement modal di `app/components/chat/ChatPage.vue`**

  Ganti wrapper sheet `fixed inset-x-3 bottom-28 ... max-h-[55vh]` menjadi `fixed inset-x-0 bottom-0 z-40 rounded-t-3xl max-h-[85dvh]` + backdrop `fixed inset-0 z-30 bg-ink/40` (klik backdrop = tutup). Tambah grabber (`aria-hidden`, visual handle) + header sticky di dalam sheet: `Live Notes (n)` + tombol X (`aria-label="Close Live Notes"`, 44px). Hapus bar `Close` bawah yang lama (yang numpuk label mic di screenshot). Tambah: ESC menutup, swipe-down menutup (minimal: `touchstart/touchend` delta-Y > 80px di header/grabber, atau `swipe` handler sederhana — pilih satu, tidak dua-duanya), kunci scroll belakang (`watch showMobileNotes` set `document.body.style.overflow`, kembalikan saat tutup/unmount). Buka sheet (`showMobileNotes = true`, termasuk dari `onSeekCorrection`) otomatis panggil `dismissHelp()`. Teruskan `hide-header` ke `DesktopSidePanel` (prop dari Task 3). Trigger `Live Notes` tambah badge count + dot koreksi baru.

- [ ] **Step 4: Run tests to verify they pass**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs`
  Expected: PASS (termasuk 2 test Task 1).

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/ChatPage.vue tests/mobile-live-notes-peek.test.mjs
git commit -m "feat(notes): true bottom-sheet modal that folds the hint panel

Generated by Mistral Vibe.
Co-Authored-By: Mistral Vibe <vibe@mistral.ai>"
```

### Task 3: Panel mode compact (tanpa header ganda di sheet)

**Files:**
- Modify: `app/components/chat/DesktopSidePanel.vue`
- Test: `tests/mobile-live-notes-peek.test.mjs` (tambah 1 test)

**Interfaces:**
- Consumes: prop baru `hideHeader?: boolean` (default `false`) dari `ChatPage.vue`.
- Produces: saat `hideHeader || force-visible-di-sheet` header `Hide notes` tidak dirender; desktop (`!forceVisible && !hideHeader`) tidak berubah.

- [ ] **Step 1: Write the failing test**

```js
test('side panel hides its own header inside the mobile sheet', () => {
  // asserts DesktopSidePanel.vue defines hideHeader prop dan
  // header 'Hide notes' bersyarat (v-if="!hideHeader" atau setara),
  // ChatPage.vue meneruskan hide-header/hideHeader ke panel di dalam sheet
})
```

- [ ] **Step 2: Run test to verify it fails**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs`
  Expected: FAIL (`hideHeader` belum ada).

- [ ] **Step 3: Implement `hideHeader` di `app/components/chat/DesktopSidePanel.vue`**

  Tambah prop `hideHeader` (default `false`); bungkus blok header (`Hide notes` button row) dengan `v-if="!hideHeader"` sehingga di sheet hanya header sheet (Task 2) yang tampil. Desktop tidak teruskan prop -> perilaku lama. Tidak ada perubahan logika Why?/save/enhancement.

- [ ] **Step 4: Run tests to verify they pass**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs tests/correction-ux-split.test.mjs tests/desktop-side-panel.test.mjs`
  Expected: PASS semua.

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/DesktopSidePanel.vue app/components/chat/ChatPage.vue tests/mobile-live-notes-peek.test.mjs
git commit -m "feat(notes): compact panel mode for the mobile sheet

Generated by Mistral Vibe.
Co-Authored-By: Mistral Vibe <vibe@mistral.ai>"
```

### Task 4: Badge trigger + full verification

**Files:**
- Modify: `app/components/chat/ChatPage.vue` (trigger `Live Notes`), `tests/correction-ux-split.test.mjs` (assertion sheet lama)
- Test: `tests/mobile-live-notes-peek.test.mjs` (tambah 1 test badge)

**Interfaces:**
- Consumes: correction count lokal Task 2.
- Produces: tidak ada API baru; deliverable = seluruh suite hijau.

- [ ] **Step 1: Write the failing test (badge)**

```js
test('live notes trigger shows count and new-correction dot', () => {
  // asserts ChatPage.vue trigger Live Notes mengandung count (sessionCorrections.length
  // atau mobileNotesCount) + dot/state koreksi baru, min target sentuh 44px
})
```

- [ ] **Step 2: Run test to verify it fails**

  Run: `node --test tests/mobile-live-notes-peek.test.mjs`
  Expected: FAIL (badge belum ada).

- [ ] **Step 3: Implement badge + update assertion sheet lama**

  Trigger `Live Notes` tampilkan `({{ count }})` + dot saat ada koreksi baru yang belum dilihat (reset saat sheet dibuka). Di `tests/correction-ux-split.test.mjs` update test `'mobile still gets a bottom sheet...'`: ganti `max-h-[55vh]` -> `max-h-[85dvh]`, `inset-x-3 bottom-28` -> `inset-x-0 bottom-0`, tambah assert backdrop + grabber, hapus assert bar `Close` lama (`shrink-0 p-2 bg-canvas border-t` sebagai close bar) karena diganti header X.

- [ ] **Step 4: Run full verification**

  Run: `node --test tests/*.test.mjs`
  Expected: PASS semua. Jika `npm run build` / `typecheck` tersedia dan cepat, jalankan sebagai tambahan; kegagalan build dicatat sebagai blocker, bukan diabaikan.

- [ ] **Step 5: Commit**

```bash
git add app/components/chat/ChatPage.vue tests/mobile-live-notes-peek.test.mjs tests/correction-ux-split.test.mjs
git commit -m "feat(notes): live notes trigger badge and sheet test updates

Generated by Mistral Vibe.
Co-Authored-By: Mistral Vibe <vibe@mistral.ai>"
```
