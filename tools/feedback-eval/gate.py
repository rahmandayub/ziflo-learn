#!/usr/bin/env python3
"""CI gate for the committed v2 metric snapshot.

The snapshot (`baseline-v2.json`) is generated from a real run and committed;
raw `runs/` stays gitignored. CI therefore never spends quota: it validates the
snapshot's shape and the thresholds recorded in it.

Locally (or in a job that does have runs), pass `--results` (the canonical
policy run) plus `--reliability-results` (the production-path run) to recompute
the same split the snapshot was generated with and enforce every threshold,
including the ones still marked `enforced: false` in the snapshot.

    python3 gate.py                          # snapshot + enforced thresholds
    python3 gate.py --results runs/policy-full-live-v4/results.jsonl \
                    --reliability-results runs/reliability-live/results.jsonl
"""
import argparse
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import eval_report  # noqa: E402

DEFAULT_BASELINE = os.path.join(HERE, "baseline-v2.json")
DEFAULT_CORPUS = os.path.join(HERE, "corpus-combined.jsonl")

# metric key in eval_report.analyse_run -> human label
METRIC_KEYS = {
    "uncertain_certain_recall_overall": "recall (certain-only, overall)",
    "precision": "precision",
    "alt_coverage": "alternative coverage (register-expected)",
    "translation_coverage": "translation_id coverage (B/I)",
    "tool_fire_pct": "tool-fire",
    "fp_rate": "false-positive rate (max)",
}


def load_baseline(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def check_metric(name, value, rule):
    kind = rule["kind"]
    bound = rule["value"]
    if kind == "min":
        ok = value >= bound
        return ok, f"{name}: {value:.2f} >= {bound:.2f}"
    ok = value <= bound
    return ok, f"{name}: {value:.2f} <= {bound:.2f}"


def validate_snapshot(path):
    failures = []
    try:
        b = load_baseline(path)
    except (OSError, json.JSONDecodeError) as e:
        return [f"cannot read {path}: {e}"]
    for key in ("_meta", "metrics", "thresholds"):
        if key not in b:
            failures.append(f"snapshot missing {key!r}")
    if failures:
        return failures
    metrics = b["metrics"]
    for key in METRIC_KEYS:
        if key not in metrics and key != "fp_rate":
            failures.append(f"metrics missing {key!r}")
    for name, rule in b["thresholds"].items():
        if name not in metrics:
            failures.append(f"threshold names unknown metric {name!r}")
            continue
        if not rule.get("enforced", True):
            print(f"SKIP  {name}: not enforced yet ({rule.get('reason', 'pending live run')})")
            continue
        ok, line = check_metric(name, float(metrics[name]), rule)
        print(("PASS  " if ok else "FAIL  ") + line)
        if not ok:
            failures.append(line)
    return failures


RELIABILITY_KEYS = ("tool_fire_pct", "uncertain_certain_recall_overall", "precision", "fp_rate")


def validate_run(baseline, corpus, results, reliability_results=None):
    """Gate one fresh run against the snapshot thresholds.

    With reliability_results, detection/reliability metrics come from that
    production-path run and the remaining (L2 coverage) metrics come from
    `results` — the same split the snapshot was generated with, so a mixed
    snapshot stays gateable.
    """
    failures = []
    m = eval_report.analyse_run(corpus, results)
    if reliability_results:
        rm = eval_report.analyse_run(corpus, reliability_results)
        for key in RELIABILITY_KEYS:
            if key in rm:
                m[key] = rm[key]
        print(f"run: {results} (rows={m['n_rows']}) + reliability: {reliability_results} corpus={corpus}")
    else:
        print(f"run: {results} (rows={m['n_rows']}) corpus={corpus}")
    for name, rule in baseline["thresholds"].items():
        if name not in m:
            failures.append(f"run has no metric {name!r}")
            continue
        # A real run is the artifact being gated, so every threshold applies,
        # including the ones pending a post-change snapshot.
        ok, line = check_metric(name, float(m[name]), rule)
        print(("PASS  " if ok else "FAIL  ") + line)
        if not ok:
            failures.append(line)
    # Regression against the committed snapshot: a drop beyond tolerance is a
    # failure even when the absolute floor is still met.
    for name, snap in baseline["metrics"].items():
        if name not in m:
            continue
        tol = baseline.get("tolerance", {}).get(name, 0.0)
        floor = snap - tol
        if float(m[name]) < floor:
            line = f"regression {name}: {m[name]:.2f} < snapshot {snap:.2f} - {tol:.2f}"
            print("FAIL  " + line)
            failures.append(line)
    return failures


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--baseline", default=DEFAULT_BASELINE)
    ap.add_argument("--corpus", default=DEFAULT_CORPUS)
    ap.add_argument("--results", default=None)
    ap.add_argument("--reliability-results", default=None,
                    help="production-path run supplying detection/reliability metrics")
    a = ap.parse_args()

    failures = validate_snapshot(a.baseline)
    if a.results:
        failures += validate_run(load_baseline(a.baseline), a.corpus, a.results,
                                 reliability_results=a.reliability_results)

    if failures:
        print(f"\n{len(failures)} failure(s):")
        for f in failures:
            print(f"  - {f}")
        sys.exit(1)
    print("\ngate: ok")


if __name__ == "__main__":
    main()
