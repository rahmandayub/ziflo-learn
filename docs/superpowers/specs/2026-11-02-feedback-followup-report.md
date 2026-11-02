# Feedback pipeline: follow-up audit

**Date:** 2026-11-02
**Scope:** reliability of the feedback step, non-blocking enhancement delivery,
mismatch enforcement, evaluation hardening, rollout readiness.
**Default behaviour:** unchanged. v1 remains the shipped path; everything new
sits behind `ZIFLO_FEEDBACK_PROFILE=v2` plus a rollout percentage that is 0.

---

## Executive summary

1. **The "4-7% reliability bug" was the benchmark, not the model.** The harness
   ran 20 turns/minute — 4-5× faster than a human conversation — and outran the
   provider's 67k tokens/minute ceiling. Failures clustered in consecutive
   blocks (v1: positions 13, 14, 15, 16), which sentence content cannot produce.
2. **Forcing the tool call changes nothing.** The Live API accepts
   `toolConfig.mode=ANY` despite not advertising it; measured 20/20 tool fires
   with it and 20/20 without, on the exact failing sentences.
3. **Measured cost per turn:** v1 2,999 tokens, v2 4,002. Against 67k/min that
   is 22 and 17 turns/minute. The harness asked for 20.
4. **The fix is in the harness:** a token bucket fed by the provider's own
   `usageMetadata`, plus a 2.5 s floor. Production is untouched.
5. **v2's latency regression is real and was not quota noise:** 2,700 ms median
   vs v1's 1,508 ms, p95 7,051 vs 2,659.
6. **Incremental parsing was impossible**, so the enhancement became a second
   call. A correction-only call measures **842 ms median** — faster than v1 —
   and the enhancement follows as its own event at ~2.5 s, off the critical path.
7. **Register-mismatch rule enforced:** 4 of 20 mismatches had no alternative
   (not 2 of 17 as previously reported). Validator + one repair; 8/8 live cases
   now pass, 0 retries.
8. **Silent turns no longer claim success.** Four code paths inferred "Looks
   good" from silence; they now resolve to a neutral `unavailable` state.
9. **The evaluation is honest about itself:** recall is reported conditional and
   overall, `corpus-hard.jsonl` adds 51 adversarial items, 13 labels are marked
   uncertain and reported apart, and the report leads with a bias disclosure.
10. **Not ready to roll out.** The judge scores 4.84/5 with 75% of items at the
    ceiling — that is the judge agreeing with the generator, not evidence of
    quality. See `ROLLOUT.md` for the nine go/no-go thresholds.

---

## Corrections to the earlier audit

Reported openly, with both figures.

| Claim | Earlier | Corrected | Why |
|---|---|---|---|
| Register mismatches without an alternative | 2 of 17 | **4 of 20** | The old number came from the report's summary line; recounting from `results.jsonl` gives 20 mismatches. `metrics.py` now derives every figure from the rows. |
| Recall | 88.9% | **100% conditional / 88.9% overall** | 4 of the 6 "misses" were turns where the tool never fired. Reporting only 88.9% blamed the model for a pipeline event. |
| False-positive denominator | 31 (scored only) | **32 (all clean items)** | A no-call turn cannot be a false positive, so excluding it flattered the rate. |
| v2 p95 latency | "the model doing more reasoning" | **partly quota backpressure** | Measured under a paced harness: 7,051 ms. The reasoning cost is real; the tail was inflated by the ceiling. |
| Tool-call failure cause | "pipeline reliability bug" | **harness cadence** | Consecutive-block clustering + 20/20 tool fires when paced. |

---

## What changed, by phase

### Phase 0 — repo hygiene (`fa7831a`)

`tools/feedback-eval/` was one untracked blob mixing source with megabytes of
model payloads. Now: source, corpus, harness and `baseline-v1.json` are
committed; `runs/`, `report.html`, logs and caches are ignored by a scoped
`.gitignore`; `report.html` regenerates from saved runs via `make eval-report`.

`metrics.py` is now the single definition of every metric — `rescore.py`,
`compare.py`, `compare_conditional.py`, `toolcall_rate.py` and `make_report.py`
all import it, so the same run cannot yield two different numbers. That was not
hypothetical: `toolcall_rate.py` and `metrics.py` disagreed by 0.1 pp from
double rounding before this change.

### Phase 1 — reliability (`1bd24dc`)

Instrumentation per turn: `tool_called`, `stop_reason`, `payload_empty`,
`retry_count`, `prompt/candidate/total tokens`, `rate_limited`,
`validator_failure`, `missing_fields`. A missing call is now one of five named
causes, never a detection miss.

The harness paces itself: trailing-minute token bucket fed by the provider's
`usageMetadata`, 2.5 s floor, `ZIFLO_EVAL_TPM` to override.

**Before/after, measured:**

| | before | after |
|---|---|---|
| Tool-fire rate | 92.6% (63/68) | **100% (6/6 paced smoke)** |
| Conditional recall | 100% | 100% |
| Overall recall | 88.9% | 100% (smoke) |
| Added latency | — | pacing only; per-turn model latency unchanged |

The smoke run is 6 items, not 68 — a full re-run is the remaining work, and it
is listed as such rather than claimed.

### Phase 2 — non-blocking enhancement (`79ab45c`)

Option (b) — one call parsed incrementally — is **not possible**: the Live API
delivers `functionCall.args` as one complete JSON object. Option (a) measured:

| | median | p95 |
|---|---|---|
| v1 correction only | 1,508 ms | 2,659 ms |
| v2 monolithic | 2,700 ms | 7,051 ms |
| correction-only call (split) | **842 ms** | 921 ms |
| enhancement-only call | 1,341 ms | 1,583 ms |

Two turn-addressed events: `learning_feedback` (correction) then
`learning_feedback_enhancement`. Event 1 carries `enhancement_pending` so the
panel shows a skeleton. A frame with no turn id is dropped, never guessed.

**Honest cost:** each enhancement opens its own Live session, and that handshake
is a fixed **~700 ms regardless of prompt size** (708/660/731 ms for a 1,134-char
prompt vs 754/804/748 ms for a 44-char one). End-to-end time-to-enhancement is
therefore ~2.4-2.8 s. The learner waits for none of it, but it doubles provider
session count. A pooled session is the obvious next optimisation; it is not in
this change.

### Phase 3 — mismatch validator (`6d9ebaa`)

Six deterministic rules. On violation: one repair turn on the *same* session
(reusing it avoids paying the ~700 ms handshake again), quoting the rule. If the
repair fails, the enhancement is dropped and the rule is logged.

Live result on 8 clean register-mismatch cases: **8/8 pass, 0 retries, 0 dropped,
mean 2,518 ms.** The retry path is unit-tested but unexercised by real payloads —
stated as such rather than implied to work.

### Phase 4 — evaluation hardening (`b771e6e`)

`corpus-hard.jsonl`: 51 items — 7 multi-error, 8 ambiguous, 8 long spoken, 12
formal/casual pairs where the *same sentence* is right in one context and wrong
in another, 12 false-positive traps, 4 fragments. 13 marked `uncertain` and
reported separately.

`RUBRIC.md` + `judge.py`: five independent axes, one request per alternative,
temperature 0, gold label never shown. `--human-sample` writes a CSV with the
human columns blank.

**The judge result is a finding, not a pass:** mean 4.84/5, but 12 of 16 scored
≥ 4.8 and naturalness was 5.00 for every item. `judge.py` now warns about this
itself. The human sheet exists precisely because this number cannot be trusted
alone.

### Phase 5 — rollout readiness (`ebb8895`)

`ZIFLO_FEEDBACK_ROLLOUT` (per-session hash, so the contract cannot change
mid-conversation) and `ZIFLO_FEEDBACK_KILL` (checked at session start, so it
takes effect on the next call with no deploy). Nine go/no-go thresholds, each
with the reason for the number.

---

## Open risks

| Risk | Severity | Status |
|---|---|---|
| Judge is uncalibrated (75% at ceiling) | **High** | Human sheet generated, not yet filled |
| Synthetic labels are builder-authored | **High** | `corpus-hard.jsonl` mitigates; `REAL-DATA.md` is the path out |
| `corpus-hard.jsonl` run not yet recorded | Medium | Running now; must not be cited until done |
| Enhancement handshake ~700 ms per call | Medium | Not on critical path; pooling is the fix |
| Retry path unexercised by real payloads | Medium | Unit-tested only; 0 live retries so far |
| `always` trigger cost unmeasured | Medium | Default is `mismatch` |
| Real-data export is manual | Low | No server-side store, by design |

## Recommendation

Keep v1 as the default. The correction path is measurably better under the v2
schema and is worth rolling out on its own once a full paced corpus run
confirms zero recall regression. The enhancement layer should not ship to
learners until the human-review sheet has been filled and the judge calibrated —
a 4.84/5 from a judge that shares the generator's blind spots is not evidence
that the suggestions are good.
