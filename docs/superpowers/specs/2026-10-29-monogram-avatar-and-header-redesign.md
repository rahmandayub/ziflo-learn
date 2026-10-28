# Design Specification: Monochromatic Monogram Avatar & Header Redesign

**Date:** 2026-10-29  
**Status:** Approved (Direction 1: Minimalist Typographic Monogram)  
**Target:** Replace cartoon clip-art avatar and cramped header with a clean, spacious typographic design.

---

## 1. Intent & Context
The current chat header uses a generic vector cartoon SVG of a bearded man for "Kai" and has a cramped three-line vertical layout with controls awkwardly placed next to the name. The user requested removing this in favor of a modern typographic initial avatar and a redesigned, professional chat header.

---

## 2. Requirements & Changes
1. **Typographic Monogram Avatar:**
   - Remove the bearded man SVG from [`TutorHeader.vue`](file:///home/rahmandayub/Projects/innatul/app/components/chat/TutorHeader.vue).
   - Render a refined, modern squircle avatar (`w-11 h-11 rounded-2xl bg-slate-900 text-white font-semibold flex items-center justify-center shadow-xs`).
   - Unified avatar styling across [`TutorHeader.vue`](file:///home/rahmandayub/Projects/innatul/app/components/chat/TutorHeader.vue) and [`ChatStream.vue`](file:///home/rahmandayub/Projects/innatul/app/components/chat/ChatStream.vue).
   - Crisp presence dot (`w-2.5 h-2.5 rounded-full border-2 border-white`) indicating status (ready/listening/speaking/error).
2. **Redesigned Header Layout:**
   - Left side: Avatar + Tutor name ("Kai") + active status pill (`● Ready`, `● Listening`, `● Speaking`) + Language/Level pill (`English · Intermediate`).
   - Right side: In-call action controls (clean flat Mute button and sleek End button), cleanly separated.
3. **Typography & Styling:**
   - Clean slate borders (`border-b border-slate-200/70`), zero cartoon elements, spacious alignment.
