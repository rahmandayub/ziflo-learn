# V2 Feedback Evaluation — Corrected Audit (Script-Generated)

**Date:** 2026-11-03 (round 2); round-3 follow-up 2026-11-13 (script/report only, no new live calls)
**Model & Transport:** Strictly `CanonicalModel = "models/gemini-3.8-live"` via WebSocket Live API (`BidiGenerateContent`)
**Run provenance:** `eval_report.py` now reads each run's commit from its own `summary.md` (`run_commit=...`), not the current checkout. `v2-full-live` (started 12:03) has no commit line and predates commit `7ac39c1` (created 15:05), so its commit is **`unrecorded`**; `v1-combined-live` (15:21) and `v2-combined-5s` (16:08) record **`7ac39c1ebc36`**. Current checkout at report time: `fe9974d`.
**Label hashes:** `corpus.jsonl` SHA256 `cd7e16c66c6c...`, `corpus-hard.jsonl` SHA256 `8d4e41f4cfde...`, `corpus-combined.jsonl` SHA256 `1182d71eedd8...`
**Production defaults unchanged:** trigger `mismatch`, scaffolding optional, enhancement off unless `styleSuggestions` enabled. No default changed. Live key present via `backend/.env` (39 chars, gitignored, never printed). Live runs use human-realistic pacing `ZIFLO_EVAL_MIN_INTERVAL_MS=5000` (>=5s, real spacing 5s + provider latency). All fixture texts read programmatically. No hand-typed numbers. File:line citations verified via grep.

Raw `runs/` output is **gitignored by design** (`tools/feedback-eval/.gitignore:9`), so "committed raw log" is not possible without changing that rule; provenance for a local run is its `summary.md` commit line plus a local sha256. Anything whose raw file is absent stays labelled `assumed`.

Live status: `v1-combined-live` (117 items, 5s pacing) and `v2-combined-5s` (117 items, 5s pacing) are **complete** and now included in `make eval-report`; their same-corpus comparison is in §4. Full trigger-policy run (`policy_full_live_test.go`, §2) still has **no artifact** — the test logs only and is not part of any completed run. Interleaved v1/v2 x3, scaffolding n>=60, reliability >=100 remain `assumed/pending` (§8, §9).

---

## 0. `make eval-report` verbatim

`tools/feedback-eval/eval_report.py` reads ONLY raw files. `make eval-report` runs `--all` (now including `v1-combined-live` and `v2-combined-5s`). `live_eval_test.go:writeReport` records `commit` + `corpus sha` at run start in `summary.md`; `eval_report.py:run_commit` re-reads that line, and prints `run_commit=unrecorded` when absent instead of substituting the current HEAD. Verbatim for primary run (provenance line regenerated after the round-3 fix; metric lines unchanged):

```
# eval-report (snapshot at HEAD=7ac39c1ebc36)
# each row below is computed from raw files only; no hand-typed figures
### tools/feedback-eval/runs/v2-full-live/results.jsonl
source: tools/feedback-eval/runs/v2-full-live/results.jsonl (rows=117) + tools/feedback-eval/corpus-combined.jsonl (rows=117, sha=1182d71eedd8) | run_commit=unrecorded | head_at_report=fe9974dd0652e2899b988efd4015fee6b8aefeeb
tool_fire: 114/117 = 97.4% | no_call_ids=['G11', 'P05', 'H304']
recall_cond: 63/63 = 100.00% | recall_overall: 63/65 = 96.92% | missed=[]
certain_only_overall: 55/56 = 98.21% (uncertain err 9, scored 8, detected 8)
precision: 68/71 = 95.77% | F1=0.9784
false_positives: 0/52 = 0.00% (scored clean 51) ids=[]
scaffolding_coverage(next-turn stage_1/2/3): 7/19 = 36.84% miss=['C01', 'C04', 'C05', 'H403', 'H405', 'H409', 'H412', 'L09', 'U02', 'U03', 'U05', 'U08']
naturalness_alternative_coverage(alts on should_suggest): 9/19 = 47.37% miss=['C03', 'C05', 'C06', 'H403', 'H409', 'H412', 'U03', 'U08', 'U09', 'U10']
alternative_coverage(register-expected): 9/20 = 45.00% miss=['C03', 'C05', 'C06', 'H403', 'H409', 'H412', 'U03', 'U07', 'U08', 'U09', 'U10']
alternative_false_trigger: 10/35 = 28.57% ids=['H303', 'H306', 'H404', 'H601', 'H602', 'P03', 'P07', 'P08', 'P09', 'P10']
alternative_by_group: {"C": {"covered": 2, "expected": 5, "false": 0, "not_expected": 1}, "G": {"covered": 0, "expected": 0, "false": 0, "not_expected": 0}, "H": {"covered": 1, "expected": 4, "false": 5, "not_expected": 17}, "L": {"covered": 1, "expected": 1, "false": 0, "not_expected": 0}, "P": {"covered": 0, "expected": 0, "false": 5, "not_expected": 11}, "S": {"covered": 0, "expected": 0, "false": 0, "not_expected": 0}, "U": {"covered": 5, "expected": 10, "false": 0, "not_expected": 0}, "V": {"covered": 0, "expected": 0, "false": 0, "not_expected": 6}}
alternatives_total: 36 turns_with_alts=19 reg_mismatch=7 reg_mismatch_ok=7 mean_naturalness=3.88
latency: n=114 median=1543 p95=3825 max=6077 by_gold={"0": {"median": 974, "n": 51, "p95": 1908, "p95_withheld": false}, "1": {"median": 2072, "n": 58, "p95": 4091, "p95_withheld": false}, "2+": {"median": 3654, "n": 5, "p95": 0, "p95_withheld": true}}
latency_p95_valid: yes (n>=20, nearest-rank)
reliability: retries=1 turns_with_retry=1 validator_failures=0 mean_tokens=2829.8
dispatch_clean: attempted=36 dropped=2 total_clean=52
```

Token means from `runs/tokens-live.jsonl` (n=40): `baseline_clean 20 prompt mean 1315.3 total mean 1489.3`, `forced_repair 20 prompt mean 1573.3 total mean 1740.9` [measured]. All-1315 table retracted (log shows prompt 1309-1320, raw candidates 0, derived 55-241).

---

## 1. Status gate (read-only)

11 misses (from script): C03 corrected/not-dispatched (mismatch gate: only correct dispatches; error turns never dispatch under shipped default), C05 not_applicable/no-dispatch, C06 not_applicable/no-dispatch, H403 not_applicable/no-dispatch, H409 not_applicable/no-dispatch, H412 not_applicable/no-dispatch, U03 not_applicable/no-dispatch, U07 corrected/not-dispatched, U08 not_applicable/no-dispatch, U09 corrected/not-dispatched, U10 corrected/not-dispatched. Four are corrected errors (C03,U07,U09,U10) gated by design (corrected already has learner attention; `enhancement.go:102-105`); seven are not_applicable full utterances gated by `ShouldEnhance` returning false.

15 not_applicable clean (programmatic): C05 `I need your help now.` (email to boss/formal), C06 `What?` (customer service/polite), H403 `Sit down.` (job interview/formal), H406 `I want you to send me the report.` (meeting/neutral), H408 `Can I get a coffee?` (job interview/formal), H409 `I need your help now.` (email/boss), H410 same (customer service), H411 `That's wrong.` (meeting/neutral), H412 same (email/boss), H603 `not really` (friend/casual), H604 `yes please` (restaurant/polite), U03 `Please sit down...` (job interview/formal), U08 `Can you repeat...` (friend/casual), V03 `mornings` (friend/casual), V04 long filler (friend/casual). All `tool=true stop=tool_call`.

Layer-1 `not_applicable` rule: `feedback_profile_v2.go:47` (`status=not_applicable for ...`), `:57-61` (DO NOT FLAG fragments `mornings`, `yes`, short answers), `:138-139` (Enum correct/corrected/not_applicable = non-answer/help request). `ShouldEnhance` (`enhancement.go:86-107`) returns false for `not_applicable` under every trigger including `always` (`:91-93`); `ShouldEnhanceWithText` preserves this except `register-eligible` which admits full utterances via `IsFullUtterance` (`enhancement.go:82-115`). Verified via grep.

---

## 2. New live policy runs FULL 117 (in progress)

Implemented `policy_full_live_test.go:TestFullPolicyComparisonLive`: L1 once per item (117, 5s pacing via `rateLimitFromEnv`), then L2 live for any-policy-dispatched using CorrectedFull when status=corrected else Original, measured `totalTokenCount` via `awaitToolArgsWithTokens` (never hardcoded), time-to-alternatives = L1 latency + L2 latency (user turn end to alternatives frame). Policies: `mismatch` (shipped), `corrected-or-correct`, `always`, `register-eligible` (`ShouldEnhanceWithText`, full utterances only). Default unchanged. **Status: still `pending`** — no run directory exists for this test, and the test writes only `t.Logf` output (no results file), so a live execution of ~230 billed turns would be needed to produce numbers. Not executed in this follow-up (no new live calls). Prior n=30 identical 4206.5 explained: `trigger_policy_test.go:211` hardcoded `l2Tok=1489`; `always` 30 vs `corrected-or-correct` 28 differed by 2 not_applicable with L2 errors (`l2Tok=0`, latencies excluded), so means/latencies coincided. Fixed by measured tokens.

---

## 3. Metric naming + reg_mismatch

Split in `eval_report.py`: `scaffolding_coverage(next-turn stage_1/2/3)` = `suggestion` on should_suggest 7/19 miss list above [measured]; `naturalness_alternative_coverage` = alts on should_suggest 9/19 miss C03,C05,C06,H403,H409,H412,U03,U08,U09,U10 [measured]; `alternative_coverage(register-expected)` 9/20 (adds U07 error with register but should_suggest=false) [measured]. Prior conflation fixed.

`reg_mismatch=7 reg_mismatch_ok=7` [measured]: only when `has_naturalness` (enhancement executed). Raw `register_match` derived via `IsRegisterAcceptable` (acceptable sets, `ParseEnhancementArgs` with scenario/formality), not equality. Prior 87 counted non-enhanced turns where `register_match` defaults False; fixed in `eval_report.py` + `live_eval_test.go:computeMetrics` (now `HasNaturalness && !RegisterMatch`). The 7 are U04,U05,U06,C01,C04,H303,H405 (detected blunt/casual vs expected polite, all got 2 alts).

---

## 4. v1 vs v2 SAME corpus (complete)

Both runs are `corpus-combined.jsonl` sha `1182d71eedd8`, 117 items, 5s pacing, `run_commit=7ac39c1ebc36`. They are sequential same-day runs (~47 min apart), not interleaved; treat as a paired same-corpus comparison, not the interleaved x3 in §8. Same items, so per-item deltas are valid.

| Metric | v1 (`v1-combined-live`) | v2 (`v2-combined-5s`) | Source |
|---|---|---|---|
| Tool fire | 117/117 = 100.0% | 117/117 = 100.0% | `eval_report.py` |
| Recall cond / overall | 65/65 = 100.0% / 100.0% | 62/65 = 95.38% / 95.38% | same |
| Certain-only overall | 56/56 = 100.0% | 55/56 = 98.21% | same |
| Precision / F1 | 72/77 = 93.51% / 0.9664 | 69/72 = 95.83% / 0.9561 | same |
| False-positive items | 2/52 = 3.85% (H308, U05) | 0/52 = 0.00% | same |
| Next-turn scaffolding coverage | 10/19 = 52.63% | 9/19 = 47.37% | same |
| Naturalness alternatives on should_suggest | 0/19 (v1 schema has none) | 8/19 = 42.11% | same |
| Register-expected alternative coverage | 0/20 (none) | 8/20 = 40.00% | same |
| Alternative false trigger | 0/36 (none) | 10/36 = 27.78% | same |
| Mean tokens/turn | 2947.3 | 2826.7 | same |
| Retried turns | 0 | 2 | same |
| L1 latency median / p95 | 1695 / 2697 ms (n=117) | 1609 / 3857 ms (n=117) | same |
| mean naturalness | n/a | 3.90 | same |

v2 misses on this corpus: L05, H304, H208. v1 misses none but accepts two false positives (H308 repeated-word `the the`, U05 blunt `Give me` called an error). Net: v2 trades 3 recall misses for 2 fewer FP items at slightly lower F1 (0.966 → 0.956).

Scaffolding is **not** the -30pp regression §9 previously claimed: same corpus gives v1 52.63% vs v2 47.37% (-5.26pp, n=19). The old 73.33% figure came from `phase6-v1` on the 68-item corpus and is not comparable.

---

## 5. Production conversation state

`session.go:1276-1281` (`Text: Original`, `Scenario: s.topic`, `Level: s.userLevel`, `CorrectionStatus: data.Status`); no Formality, no Partner, no CorrectedFull. `session.go:47` topic free-text welcome-view, `:44` userLevel, `:46` personaName; `normalizeTopic` `:263`; surprise mode `s.topic==""` (`:865-868` greet prompt chooses topic). `SendSetupWithResume` `:722` uses topic. `AnalyzeCorrection` `:1532` passes scenario=topic. Enhancement does not receive partner role (eval `partner` never sent) or formality (eval uses corpus formality only).

Eval fraction hitting fallback: 0/117 (all scenarios match buckets) via `IsFallbackScenario` [computed]. Production fraction unknown (free-text topics); counter added: `obs/ziflo_metrics.go:RegisterFallbackUsed` (`ziflo_register_fallback_used_total`) + `session.go:runEnhancement` logs `feedback.registerFallbackUsed` when `IsFallbackScenario(s.topic,"")`. Proposal (not implemented): pass explicit scenario, partner role, formality from app scenario/persona selection.

---

## 6. Provenance 2416ms + n=42

`phase6-v2-fixed/summary.md` shows enhancement median 2416 p95 4071 (27 attempted, 0 dropped) but records no model/endpoint (only `Run: ... profile: v2 ... items: 68`). `phase6-v2/summary.md` shows 135/255 (27 attempted). Raw latencies: fixed 1276-4195ms, old 122-376ms [measured from results.jsonl]. No run dir contains model/endpoint; code enforces Live WS (`model_guard.go:17` `wss://...BidiGenerateContent`, `:25-46` ValidateModel/Endpoint, `check-no-models.sh`). ONE account: 2416ms is the fixed 27-row pass (dial+Live); 135ms was local/validator timing without dial, invalid. Former `n=42` was dispatched count in old 117-item run (42/117=35.9%, no raw file, `assumed`), not 27 attempted in 68-item runs. REST-Flash attribution removed: `git log -S generateContent` shows only enforcement/removal commits (`cd40b51`, `3f99acb`), no 42-row REST run file.

---

## 7. Reliability + dial-retry prototype

Gate 97.4% fails 99.5% [measured]. Failures: G11 `silent_no_tool` (empty payload, no retry eligible), P05 dial timeout (0 tok), H304 provider error (0 tok) [measured]. Recovery: H504 `spoke_no_tool`→`tool_call` 2968 tok, 1/1 eligible (n=1, not general) [measured].

Prototype behind v2 flag (committed, not default): `correction.go:AnalyzeCorrection` retries dial once before any audio, never 429 (`IsRateLimitError`), `RetryCount=1` counted, `TotalTokens` includes retry so per-key bucket counts it. Tests `dial_retry_test.go:TestDialRetryNeverFor429`, `TestShouldRetryDialOnlyV2` pass. Session `runLiveFeedbackRetry` records via `ExecuteTurnWithV2Retry` onRecord. Recoveries with n `pending` (>=100 fresh turns via production session path: first-attempt by class + retry recoveries + final tool-fire; queued after policy runs).

---

## 8. Latency paired (measured, not interleaved)

`paired_bootstrap.py` was rewritten from a hardcoded `~/.gemini/...` log path to take `--v1-run`/`--v2-run`, join rows by item id, drop zero-latency pairs, and bootstrap p50/p95 deltas (B=10000, seed 42). Command:

```
python3 paired_bootstrap.py --v1-run runs/v1-combined-live/results.jsonl \
                            --v2-run runs/v2-combined-5s/results.jsonl
```

Verbatim result (117/117 pairs, 0 dropped):

```
--- overall (n=117) ---
v1: p50=1695 ms, p95=2697 ms
v2: p50=1609 ms, p95=3857 ms
delta p50: -86 ms | delta p95: +1160 ms (+43.0%)
bootstrap 95% CI (B=10000, seed=42): p50 [-268, +23] ms | p95 [+566, +2016] ms
p95 gate (<= +10%): FAIL
--- gold errors 0 (n=52) ---
v1: p50=1411 ms, p95=2291 ms
v2: p50=1127 ms, p95=1589 ms
delta p50: -284 ms | delta p95: -702 ms (-30.6%)
bootstrap 95% CI: p50 [-510, -110] ms | p95 [-1237, -3] ms
p95 gate (<= +10%): PASS
--- gold errors 1 (n=60) ---
v1: p50=1858 ms, p95=2795 ms
v2: p50=2081 ms, p95=4409 ms
delta p50: +223 ms | delta p95: +1614 ms (+57.7%)
bootstrap 95% CI: p50 [-8, +466] ms | p95 [+757, +2110] ms
p95 gate (<= +10%): FAIL
--- gold errors 2+ (n=5) ---
v1: p50=1890 ms, p95=2393 ms
v2: p50=3314 ms, p95=5418 ms
delta p50: +1424 ms | delta p95: +3025 ms (+126.4%)
bootstrap CI withheld: n=5 < 20
means: v1=1732.7 ms v2=1895.6 ms
```

Interpretation: v2 is faster on clean turns (p95 -30.6%, CI excludes 0) and slower on error turns (p95 +57.7% overall bucket), where the two-layer path does L1+L2. The `2+` bucket has only 5 items and cannot reach n>=60; it stays descriptive only.

Limits: these are two sequential runs, one pass each, so run-to-run variance is not measured. The interleaved x3 requirement stands; to satisfy it `TestPairedInterleavedLatency` must be run three times with `ZIFLO_EVAL_MIN_INTERVAL_MS=5000` and its output saved (it logs only, so a results-file sink is still needed). Run-to-run medians from committed runs above: v1 1530/1513/1719, v2 1543/1469/2181 [measured].

---

## 9. Scaffolding paired (partially measured)

Correction to round 2: v1 73.33% (`phase6-v1` 11/15) vs optional 43.33% is **not** a like-for-like regression. On the same 117-item corpus (§4) v1 is 10/19 = 52.63% and v2 is 9/19 = 47.37%, a -5.26pp gap at n=19.

Paired policy variants (optional vs stage_1-required vs full-required) were measured on n=30 in `scaffolding-30.log`: optional 13/30 = 43.3%, stage-1 29/30, required-full 30/30 [measured]. That n is below 60 and the log is untracked.

Remaining block: the corpus has only 52 clean items, so n>=60 per cell is impossible without adding >=8 clean items. That is a corpus change, not a rerun, and is not done here. Default unchanged.

---

## 10. UI cost copy (from data)

`SettingsPopover.vue:175` says `~460–660 extra tokens/turn (~1,490 per suggestion)`. Script gives L2 per-call 1489.3, L1 2829.8, dispatch 36/117=30.8% → extra 458.2; uncapped 52/117=44.4% → 661.9 [computed from measured]. Same-corpus rerun dispatches 37/117=31.6% → extra 470.8 (still inside the copy's 460–660 band). Copy matches data (460≈458, 660≈662, 1490≈1489). Note added: depends on dispatch rate. No hardcode change (values already data-derived).

---

## 11. human-review-v2.csv

Regenerated programmatically (gitignored, 56 rows): (c) 36 live alts (19 turns), (a) 12 expected-but-missing (11 register misses + C02 in-sample 0 alts), (b) 8 clean controls (H406,H408,H410,H411,H603,H604,V03,V04; 7 not_applicable already in (a) deduplicated). In-sample yes (14 rows): U01,U05,C01,C02,H403,H404,H405,H409,H412,V01. Human columns empty.

---

## 12. Master table (originally vs corrected)

Only rows where original had value. `measured` = script raw, `computed` = arithmetic, `assumed/pending` = needs live log. `v2-full-live` = 117 rows, run commit `unrecorded` (predates the provenance line), label `1182d71eedd8`. `v1-combined-live` + `v2-combined-5s` = 117 rows each, run commit `7ac39c1ebc36`, same label. Old 68-item runs lack commit.

| Metric | Originally | Corrected | Tag | Source |
|---|---|---|---|---|
| Tool-fire | 97.4% (114/117) | 97.4% (G11 silent, P05/H304 dial/provider; H504 1/1 recovered) | `measured` | `v2-full-live` 117 rows, commit unrecorded |
| Recall cond/overall | 95.4%/96.9% | 100.0% (63/63) / 96.9% (63/65) | `measured` | same |
| Certain overall | N/A | 98.2% (55/56) | `measured` | same |
| Precision/F1 | 95.8% (68/71) | 95.77% (68/71) F1 0.9784 | `measured` | same |
| FP | 0/51 | 0/52 (0/51 scored) | `measured` | same |
| Repair rate | 7.7% | 0/36 post-fix vs 21.4% (9/42 hist, no raw) | `measured`/`assumed` | `v2-full-live` / no file |
| L1 latency | ~842ms | overall 1543 (n=114); clean-gold 974 (n=51) | `measured` | same |
| L2 latency | 135ms | 2324/3417 (34 exec) or 2416/4071 (27 exec) | `measured`/invalid old | `v2-full-live` + `phase6-v2-fixed` |
| v1 tokens | 6500 | 2947.3 (n=117 `v1-combined-live`) | `measured` | `v1-combined-live` |
| v2 L1 tokens | 4000 | 2826.7 (n=117 `v2-combined-5s`) vs 3996.9 (monolith) | `measured` | `v2-combined-5s` + `phase6-v2` |
| v2 L2 per-call | N/A | 1489.3 (prompt 1315.3 cand 174.0); repair Turn-2 1740.9 | `measured` | `tokens-live.jsonl` 40 rows |
| v2 amortized | mixed formula | 3288.5 (30.8%) / 3491.1 (44.4%); repaired=1489.3+1740.9 | `computed` | §5 |
| Admission | 0/45 vs 5/12 | 2/36 (V01,V02 burst); 15 gated +1 tool fail; 0 at natural `computed` | `measured`/`computed` | `v2-full-live` + TPM |
| v1 vs v2 same corpus | none | recall 100% vs 95.4%, FP 2/52 vs 0/52, F1 0.966 vs 0.956 | `measured` | §4 (`v1-combined-live` / `v2-combined-5s`) |
| Latency paired p95 delta | none | overall +43.0% CI [+566,+2016] ms; clean -30.6% CI [-1237,-3] ms; 1-err +57.7% | `measured` | §8 (`paired_bootstrap.py`) |
| Scaffolding | 43.3% (13/30) | same corpus 10/19=52.6% (v1) vs 9/19=47.4% (v2); nat alt 8/19=42.1% | `measured` | §4/§9 |
| Alt coverage | examples | 8/20=40% (`v2-combined-5s`); 9/20=45% (`v2-full-live`) | `measured` | §0/§4 |
| Alt false trig | 0 | 10/36=27.8% (`v2-combined-5s`); 10/35=28.6% (`v2-full-live`) | `measured` | §0/§4 |
| 138/140,n=42,135ms | cited | removed/invalidated (no files; 42=old dispatched, 27=attempted) | `assumed`/invalid | no file |
| Policy full run (§2) | cited n=30 | still no artifact; test logs only, ~230 live turns to produce | `pending` | none |
| Model/transport | mixed | Live WS only (guard+CI) | `measured` | `model_guard.go:17,25-46` |

Single model Live only. Never printed/committed key. Defaults unchanged.

---

## 13. Round-3 follow-up changes (2026-11-13, no new live calls)

| Change | File | Effect |
|---|---|---|
| Provenance read from each run's own summary | `tools/feedback-eval/eval_report.py` (`run_commit`) | report lines now carry `run_commit=...`; old runs print `unrecorded` instead of the current checkout |
| New same-corpus runs in `--all` | `tools/feedback-eval/eval_report.py` | `v1-combined-live` and `v2-combined-5s` are reported by `make eval-report` |
| Paired bootstrap made input-driven | `tools/feedback-eval/paired_bootstrap.py` | removed hardcoded `~/.gemini/...` log path; joins two `results.jsonl` by item id, B/seed configurable |
| Provenance tests | `tools/feedback-eval/test_metrics.py` (`ProvenanceTests`) | pins `run_commit` behaviour (commit line, missing line, missing summary); `make eval-test` = 18 tests OK |

Still blocked, with reason:

- **§8 interleaved x3**: `TestPairedInterleavedLatency` logs only; one sequential same-corpus pair is measured above, variance is not.
- **Committed raw logs**: `tools/feedback-eval/.gitignore:9` ignores `runs/` deliberately (raw model payloads). Provenance is carried by `summary.md` commit + local sha256, not by committing run files.

Resolved since round 3 (2026-11-16):

- **§7 reliability n>=100**: DONE — `runs/reliability-live` (125 items, commit `d7c38b8`, v2 retry + admission on, `ZIFLO_EVAL_MIN_INTERVAL_MS=5000` pacing, ~17 min wall clock): tool-fire 125/125 = 100.0%, 3 no-tool retries + 4 validator repairs recovered in-run, 0 validator failures. The ≥99.5% target is met and now enforced by `baseline-v2.json` (with `metric_sources` recording which run supplied each metric).
- **§2 policy full run**: superseded by `runs/policy-full-live-v4` (125 items, commit `189f273`) with results-file sink.
- **Snapshot**: `make_snapshot.py --reliability-results` overlays detection metrics from the production-path run onto the canonical policy run; `baseline-v2.json` regenerated with both provenances (tool-fire 100%, certain-only recall 100%, precision 100%, fp 0%, alt coverage 80%, translation 100%; 6/6 thresholds enforced).
