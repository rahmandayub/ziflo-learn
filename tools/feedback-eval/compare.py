#!/usr/bin/env python3
"""Side-by-side comparison of two feedback-eval runs.

Reads both runs through metrics.py, so a number here is by construction the
same number `rescore.py` prints. The table separates tool-fire rate from
detection on purpose: a missing tool call must never be read as a missed
correction.

    python3 tools/feedback-eval/compare.py \
        --before tools/feedback-eval/runs/baseline-v1/results.jsonl \
        --after  tools/feedback-eval/runs/v2-final/results.jsonl \
        --corpus tools/feedback-eval/corpus.jsonl

    # regression check against the committed baseline
    python3 tools/feedback-eval/compare.py --baseline \
        --after tools/feedback-eval/runs/v2-final/results.jsonl \
        --corpus tools/feedback-eval/corpus.jsonl
"""
import argparse
import json
import os
import sys

import metrics

HERE = os.path.dirname(os.path.abspath(__file__))


def _delta(before, after, higher_is_better=True):
    """Return a signed delta string plus a pass/fail marker.

    Regression is defined conservatively: any drop in a higher-is-better
    metric or rise in a lower-is-better one is flagged, even if small. The
    reader decides whether it matters; the tool does not hide it.
    """
    d = after - before
    if abs(d) < 0.05:
        return "0", ""
    ok = (d > 0) == higher_is_better
    return f"{d:+.1f}", "" if ok else "  ← REGRESSION"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--before", help="results.jsonl for the reference run")
    ap.add_argument("--after", required=True, help="results.jsonl for the new run")
    ap.add_argument("--corpus", required=True)
    ap.add_argument(
        "--baseline",
        action="store_true",
        help="use the committed baseline-v1.json metrics instead of a --before run",
    )
    a = ap.parse_args()

    gold = {d["id"]: d for d in metrics.load_jsonl(a.corpus)}
    after = metrics.analyse(metrics.load_jsonl(a.after), gold)

    if a.baseline:
        with open(os.path.join(HERE, "baseline-v1.json"), encoding="utf-8") as f:
            before = json.load(f)
        before_label = "v1 baseline (committed)"
    elif a.before:
        before = metrics.analyse(metrics.load_jsonl(a.before), gold)
        before_label = "before"
    else:
        ap.error("pass --before <results.jsonl> or --baseline")

    def g(m, *path):
        for p in path:
            m = m[p]
        return m

    rows = [
        # (label, accessor, higher_is_better, fmt)
        ("Tool-fire rate", ("tool_fire", "rate_pct"), True, "{:.1f}%"),
        ("Turns with no tool call", ("tool_fire", "no_call"), False, "{}"),
        ("Conditional recall", ("detection", "recall_pct"), True, "{:.1f}%"),
        ("Overall recall", ("detection", "overall_recall_pct"), True, "{:.1f}%"),
        ("Precision", ("detection", "precision_pct"), True, "{:.1f}%"),
        ("F1", ("detection", "f1"), True, "{:.3f}"),
        ("False-positive rate", ("false_positives", "rate_pct"), False, "{:.1f}%"),
        ("Suggestion coverage", ("suggestions", "coverage_pct"), True, "{:.1f}%"),
        ("Register-mismatch coverage", ("enhancement", "coverage_pct"), True, "{:.1f}%"),
        ("Retry rate", ("reliability", "retry_rate_pct"), False, "{:.1f}%"),
        ("Validator failure rate", ("reliability", "validator_failure_rate_pct"), False, "{:.1f}%"),
        ("Latency median", ("latency_ms", "median"), False, "{} ms"),
        ("Latency p95", ("latency_ms", "p95"), False, "{} ms"),
    ]

    print(f"| Metric | {before_label} | after | delta |")
    print("|---|---|---|---|")
    for label, path, hib, fmt in rows:
        b, f = g(before, *path), g(after, *path)
        delta, flag = _delta(float(b), float(f), hib)
        print(f"| {label} | {fmt.format(b)} | {fmt.format(f)} | {delta}{flag} |")

    print()
    print(f"After run: {after['items']} items, {after['tool_fire']['fired']} tool calls.")
    if after["tool_fire"]["no_call_ids"]:
        print(f"No tool call on: {', '.join(after['tool_fire']['no_call_ids'])}")
    if after["detection"]["missed_ids"]:
        print(f"Tool fired but span missed: {', '.join(after['detection']['missed_ids'])}")


if __name__ == "__main__":
    sys.exit(main())
