# Feedback Quality: Architectural Plan to Near-Perfect Accuracy

Goal: raise measured v2 feedback quality (detection + generation) to acceptance gates below, judging by output quality, not latency. Live runs in scope; shipped production defaults stay frozen (new behavior behind existing flags/triggers only).

Decisions (user-confirmed): live runs included · defaults frozen · `translation_id` filled (not dropped) · deterministic policy table in code · user performs 60-item human labeling · backend-only context plumbing · CI gates on committed metrics snapshot.

## A. Measurement foundation (do first; everything else is unverifiable without it)

1. `tools/feedback-eval/corpus-combined.jsonl`: add missing gold spans S06 (`in class → in the class`), H104 (`it → them`); reconcile H305 (`discussed about` — flag-policy in D makes it a second real error, update gold to 2 errors).
2. `tools/feedback-eval/metrics.py` + `eval_report.py`: accept `acceptable` correction sets per item (H204 two valid answers, H512 `was`/`were`); count adjudicated-valid extra spans as TP, not FP; add `translation_coverage` line for B/I alternatives.
3. Gate on `certain_only_overall` (currently 55/56 = 98.21%), not raw recall; keep raw recall reported alongside.

## B. Human adjudication — SKIPPED by product decision (2026-11-13)

The user has no capacity for the 60-item labeling pass. Consequences:

- H304/H208 decisions are settled by the deterministic policy table in C instead of human adjudication.
- The 0–5 naturalness judge stays uncalibrated; the human naturalness/kappa gate is dropped.
- Extra-span TPs are pinned by the corpus `acceptable` entries in A, not by a blind review.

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

## J. Live validation runs — PARTIALLY DONE (2026-11-13)

16. Results sinks are in place (`results.jsonl` + `summary.md` with commit/corpus line) for `policy_full_live_test.go`, `TestPairedInterleavedLatency`, and the shared helper `run_sink_test.go`. Both tests now accept `ZIFLO_EVAL_LIMIT` for short runs.
    - Completed: full policy run on 125 items (`runs/policy-full-live-v4`): tool-fire 120/125 = 96.0%, certain-only recall 54/56 = 96.4%, precision 100%, FP 0%, alternative coverage 16/20 = 80%, `translation_id` coverage 50/50 = 100%.
    - Completed (2026-11-16): full production-path reliability run on 125 items (`runs/reliability-live`, commit `d7c38b8`, v2 retry + admission on; ~17 min wall clock, human-realistic pacing via `ZIFLO_EVAL_MIN_INTERVAL_MS=5000`): **tool-fire 125/125 = 100.0%** (3 no-tool retries + 4 validator repairs, 0 validator failures), certain-only recall 56/56 = 100%, precision 73/73 = 100%, FP 0/61. Meets the ≥100-turn gate and the ≥99.5% target.
    - Not completed: interleaved v1/v2 ×3. A 125-item 5s-pacing pass takes ~17–22 minutes, and the provider quota was exhausted around turn 50 of an earlier reliability pass (`websocket close 1011: Resource has been exhausted`); the 2026-11-16 run cleared it. Deferred until quota/capacity allows.
17. Corpus additions done: 8 clean items H605–H612 (`corpus-hard.jsonl`); combined corpus is now 125 items.
18. Snapshot overlay done (2026-11-16): `make_snapshot.py --reliability-results` takes detection/reliability metrics (tool-fire, certain-only recall, precision, fp-rate) from the production-path run and keeps L2 coverage (alt/translation) from the canonical policy run, which forces L2 for every item. `baseline-v2.json` regenerated with both provenances plus a `metric_sources` map; the tool-fire floor was raised to the plan's 99.5% target; tests in `test_make_snapshot.py` pin the overlay split.

## Acceptance gates

| Metric | Now | Target |
|---|---|---|
| Recall, certain-only adjudicated | 100% (56/56, `runs/reliability-live`) | ≥ 98% |
| Precision, extras counted | 100% (73/73, `runs/reliability-live`) | ≥ 98% |
| Prompt-rule alternative coverage | 16/20 = 80% (L2 forced, `runs/policy-full-live-v4`) | 100% |
| `translation_id` B/I | 100% (50/50 policy run; 18/18 reliability run) | 100% |
| Human naturalness / kappa | none | skipped (no labeling capacity) |
| Tool-fire | 125/125 = 100% (`runs/reliability-live`, 2026-11-16) | ≥ 99.5% |
| Uncertain-item flip rate ×3 runs | unmeasured (quota-limited) | 0 |

Realistic ceiling: F1 ~0.98–0.99 (label ambiguity is irreducible); "perfect" = stable policy decisions + human-validated quality, not 1.0.

## Risks

- Policy table hardcodes linguistics in Go: mitigate by keeping the table tiny (the 15 uncertain items only), reviewed in code review, mirrored in prompt text.
- `translation_id` adds L2 tokens/cost on every B/I alternative: bounded (2 alts max) and off the critical path.
- Human labeling is the schedule bottleneck: B depends on it, but C–I proceed in parallel.
- H304 tolerate-vs-flag and H305 gold change are product calls embedded above as defaults; reversible in one line each.
