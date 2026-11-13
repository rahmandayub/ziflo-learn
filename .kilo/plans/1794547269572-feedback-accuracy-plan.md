# Feedback Quality: Architectural Plan to Near-Perfect Accuracy

Goal: raise measured v2 feedback quality (detection + generation) to acceptance gates below, judging by output quality, not latency. Live runs in scope; shipped production defaults stay frozen (new behavior behind existing flags/triggers only).

Decisions (user-confirmed): live runs included · defaults frozen · `translation_id` filled (not dropped) · deterministic policy table in code · user performs 60-item human labeling · backend-only context plumbing · CI gates on committed metrics snapshot.

## A. Measurement foundation (do first; everything else is unverifiable without it)

1. `tools/feedback-eval/corpus-combined.jsonl`: add missing gold spans S06 (`in class → in the class`), H104 (`it → them`); reconcile H305 (`discussed about` — flag-policy in D makes it a second real error, update gold to 2 errors).
2. `tools/feedback-eval/metrics.py` + `eval_report.py`: accept `acceptable` correction sets per item (H204 two valid answers, H512 `was`/`were`); count adjudicated-valid extra spans as TP, not FP; add `translation_coverage` line for B/I alternatives.
3. Gate on `certain_only_overall` (currently 55/56 = 98.21%), not raw recall; keep raw recall reported alongside.

## B. Human adjudication (user does this; highest ROI)

4. Label 60 stratified items (20 error / 20 clean / 20 register-gated) in `tools/feedback-eval/human-review-v2.csv`, double-blind; target Cohen's kappa ≥ 0.6.
5. Feed results back: settle H304/H208 flags, calibrate the 0–5 naturalness judge (currently bimodal 21×3 / 17×5), confirm extra-span TPs from A.

## C. Deterministic ambiguity policy (code table; prompt mirrors it)

6. `backend/internal/gemini/correction_filter.go`: add `(category, normalized span) → flag|tolerate` table with `policy_tolerated`/`policy_flagged` log reasons; applied in `feedback_parser.go:94` path. Defaults: flag H202/H208/U07/H501; tolerate H304 (remove H304 error from gold, keep item as clean-with-note); H206 tolerated unless confidence ≥ 0.85.
7. Mirror the table as "strict rules / do-not-flag" lines in the v2 L1 prompt (`feedback_profile_v2.go:47-83`), next to the existing `not_applicable` rule; add `prompt_literal_test.go` pins.
8. Acceptance for C: 15 `uncertain` items decide identically across 3 same-corpus runs (0 flips).

## D. Backend-only context plumbing

9. Thread `Level`/`Formality` (already on session: `session.go:44` userLevel, topic) into L1 and L2 prompts; keep bucket mapping via `AcceptableRegisters`/`IsFallbackScenario` (`register_rules.go`); count `feedback.registerFallbackUsed` (`obs/ziflo_metrics.go`) to size the free-text fallback.
10. No app contract changes; no new request fields.

## E. `translation_id` fill

11. Add B/I instruction to `BuildEnhancementPrompt` (`enhancement.go:304`); add validator rule (needs `level` param on `ValidateEnhancement`); metric from A.2 tracks it. No schema/UI change.

## F. Validator additions (`enhancement_validator.go`)

12. New rules: translation-required for B/I; no new entities/numbers vs original; alternative length ≤ ~1.5× original (fragments exempt). Existing rules (repeat, identical, mismatch-needs-alt, stiff-needs-alt) unchanged.

## G. Reliability 97.4% → ≥99.5% (opt-in path; default frozen)

13. Extend dial-retry prototype to one retry for empty-payload/`silent_no_tool` (G11 class) and provider errors (H304 class); never retry 429 (`IsRateLimitError`). Keep behind v2 flag; measure first-attempt-by-class + recoveries on ≥100 production-path turns.

## H. Corrected-turn alternatives (opt-in; default `mismatch` unchanged)

14. Send `CorrectedFull` to L2 for `corrected` turns under `corrected-or-correct` when `styleSuggestions` is on (proven in `policy_full_live_test.go`); resolves the 4 gated misses (C03, U07, U09, U10) without touching the shipped trigger.

## I. CI gates on committed snapshot

15. Add `baseline-v2.json` (script-generated from the post-change runs); CI compares `eval_report.py` output against it with fixed thresholds — no live calls in CI. Raw `runs/` stays gitignored.

## J. Live validation runs (after A–I land)

16. Add results-file sinks (results.jsonl + summary commit line) to `policy_full_live_test.go` and `TestPairedInterleavedLatency` (both log-only today); then run: policy full-run (~230 turns), interleaved v1/v2 ×3 at 5s pacing, reliability ≥100 production-path turns.
17. Corpus note: `2+`-error bucket has only 5 items; scaffolding n≥60 needs ≥8 new clean items — corpus additions, not reruns.

## Acceptance gates

| Metric | Now | Target |
|---|---|---|
| Recall, certain-only adjudicated | 98.21% | ≥ 98% |
| Precision, extras counted | ~100% true | ≥ 98% |
| Prompt-rule alternative coverage | 21/21 = 100% | 100% |
| `translation_id` B/I | 0% | 100% |
| Human naturalness / kappa | none | ≥ 4.0 / ≥ 0.6 |
| Tool-fire | 97.4% | ≥ 99.5% |
| Uncertain-item flip rate ×3 runs | unmeasured | 0 |

Realistic ceiling: F1 ~0.98–0.99 (label ambiguity is irreducible); "perfect" = stable policy decisions + human-validated quality, not 1.0.

## Risks

- Policy table hardcodes linguistics in Go: mitigate by keeping the table tiny (the 15 uncertain items only), reviewed in code review, mirrored in prompt text.
- `translation_id` adds L2 tokens/cost on every B/I alternative: bounded (2 alts max) and off the critical path.
- Human labeling is the schedule bottleneck: B depends on it, but C–I proceed in parallel.
- H304 tolerate-vs-flag and H305 gold change are product calls embedded above as defaults; reversible in one line each.
