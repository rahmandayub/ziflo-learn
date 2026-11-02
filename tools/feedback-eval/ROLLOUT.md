# Rollout checklist — feedback profile v2

Status: **not approved for rollout.** This document defines what approval would
require. v2 remains opt-in (`ZIFLO_FEEDBACK_PROFILE=v2`), the rollout percentage
is 0, and v1 is the default.

## What is being rolled out

Two separable changes, deliberately shipped together but gated separately:

1. **Correction contract** — unchanged in spirit; the v2 profile makes the
   correction call smaller (no enhancement fields) and it is measurably faster
   than v1 as a result.
2. **Enhancement layer** — a second, non-blocking call that offers register
   alternatives. New capability. This is the risky part.

The kill switch disables both for every session, immediately.

## Flags

| Env | Meaning | Default |
|---|---|---|
| `ZIFLO_FEEDBACK_PROFILE` | `v2` forces the profile for all sessions | unset (v1) |
| `ZIFLO_FEEDBACK_ROLLOUT` | `0-100`, percentage of sessions hashed onto v2 | `0` |
| `ZIFLO_FEEDBACK_KILL` | truthy disables v2 regardless of the two above | `0` |
| `ZIFLO_ENHANCEMENT_TRIGGER` | `mismatch` / `always` / `off` | `mismatch` |

Assignment is per **session**, hashed from the session id, so a learner never
sees the contract change mid-conversation and a retry lands in the same arm.

## Go / no-go thresholds

All must hold on a rolling 7-day window at the target percentage before the
percentage is raised.

| # | Metric | Threshold | Why this number |
|---|---|---|---|
| 1 | Tool-fire rate | **>= 99.5%** | A missing call means the learner got nothing. 99.5% is ~1 turn in 200; below that the panel feels unreliable. |
| 2 | Time-to-correction p95 | **within +10% of v1** | The correction is the product. Measured today: the split correction call is 842 ms median vs v1's 1,508 ms, so there is headroom. |
| 3 | Conditional recall | **zero regression vs v1 baseline** | `baseline-v1.json` is the reference. Any drop means the smaller schema lost an error it used to catch. |
| 4 | Validator failure rate | **< 2%** | Above 2%, the prompt and the validator have drifted and enhancements are being dropped. |
| 5 | Retry rate | **< 10%** | A retry is a second model call. Above 10%, cost per turn rises materially. |
| 6 | Feedback-unavailable rate | **< 1%** | This is the rate at which the learner is told nothing. It must never be read as "correct". |
| 7 | Enhancement open rate | **>= 15%** | If learners never expand the card, the capability is not earning its cost. |
| 8 | Enhancement dismiss rate | **< 30%** | High dismissal means the alternatives are noise. |
| 9 | Session length (guardrail) | **no drop > 5%** | The only real guardrail: feedback must not make the conversation worse. |

## Telemetry

Already emitted by this change:

- `ziflo_enhancement_retried_total`
- `ziflo_enhancement_validator_failure_total{rule}`
- `ziflo_feedback_unavailable_total{reason}`

Still needed before rollout (not in this change):

- `time_to_correction_seconds` (histogram, turn start → correction frame)
- `time_to_enhancement_seconds` (histogram, correction frame → enhancement frame)
- `enhancement_shown_total` / `enhancement_opened_total` / `enhancement_dismissed_total`
- `feedback_profile{session}` gauge, so the A/B split is visible in dashboards

## Pre-rollout steps

- [ ] Run the full corpus under both profiles, back to back, and commit the
      resulting `baseline-v2.json` next to `baseline-v1.json`.
- [ ] Run `corpus-hard.jsonl` under both profiles. Report the delta separately:
      the hard set is where a quality regression will show first.
- [ ] Complete the human-review sheet (`human-review-v2.csv`) for at least 20
      suggestions and record the judge-vs-human disagreement rate. The judge
      scored 4.84/5 with 75% of items at the ceiling, which is not yet evidence
      that the suggestions are good.
- [ ] Confirm the enhancement pool's cost per session at the target trigger.
      `mismatch` runs on clean turns only; `always` doubles the call count.
- [ ] Verify the kill switch on a staging deploy: flip it, start a session,
      confirm no enhancement frame and no second socket.

## Rollout sequence

1. **Internal only.** `ZIFLO_FEEDBACK_PROFILE=v2` on the dev/staging deploy.
   Watch metrics 1-6 for a week.
2. **5%.** `ZIFLO_FEEDBACK_ROLLOUT=5`. All nine metrics.
3. **25%**, then **50%**. No step is skipped; each holds for a week.
4. **100%**, then remove the default-to-v1 path in a separate change.

## Rollback

Set `ZIFLO_FEEDBACK_KILL=1` and restart. This is checked at session start, so it
takes effect on the next call — no deploy, no data migration, and no in-flight
session is disturbed mid-conversation. If the defect is in the correction
contract itself, also unset `ZIFLO_FEEDBACK_PROFILE`.

## Open risks

| Risk | Severity | Note |
|---|---|---|
| **Judge is not calibrated.** | High | 4.84/5 with 75% at ceiling; the judge shares the generator's blind spots. Human sheet not yet filled. |
| **Enhancement latency is ~2.5 s**, of which ~0.7 s is a per-call session handshake. | Medium | Not on the critical path, but it doubles provider session count. A pooled session would remove most of the setup cost. |
| **Retry path is unexercised by real payloads.** | Medium | 8/8 live cases passed with 0 retries. The repair path is unit-tested only. |
| **`always` trigger cost is unmeasured.** | Medium | Default is `mismatch`; `always` doubles calls per turn. |
| **Synthetic corpus labels are builder-authored.** | High | `corpus-hard.jsonl` mitigates; it does not remove the bias. |
| **Real-data path depends on a manual browser export.** | Low | There is no server-side store by design, so this cannot be automated without changing the logging policy. |
| **`corpus-hard.jsonl` has not been run yet.** | Medium | It exists and is committed, but no live run has been recorded against it. Do not cite it as evidence until it has. |
