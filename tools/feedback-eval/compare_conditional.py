#!/usr/bin/env python3
"""Conditional vs overall detection, before and after.

Kept as its own command because the distinction is the audit's main finding and
it deserves a dedicated, quotable output. Numbers come from metrics.py.

    python3 tools/feedback-eval/compare_conditional.py --baseline \
        --after tools/feedback-eval/runs/v2-final/results.jsonl \
        --corpus tools/feedback-eval/corpus.jsonl
"""
import argparse
import json
import os
import sys

import metrics

HERE = os.path.dirname(os.path.abspath(__file__))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--before")
    ap.add_argument("--after", required=True)
    ap.add_argument("--corpus", required=True)
    ap.add_argument("--baseline", action="store_true")
    a = ap.parse_args()

    gold = {d["id"]: d for d in metrics.load_jsonl(a.corpus)}
    after = metrics.analyse(metrics.load_jsonl(a.after), gold)
    if a.baseline:
        with open(os.path.join(HERE, "baseline-v1.json"), encoding="utf-8") as f:
            before = json.load(f)
        before_label = "v1 baseline"
    elif a.before:
        before = metrics.analyse(metrics.load_jsonl(a.before), gold)
        before_label = "before"
    else:
        ap.error("pass --before <results.jsonl> or --baseline")

    def row(label, path, fmt):
        b = path(before)
        f = path(after)
        print(f"| {label} | {fmt.format(b)} | {fmt.format(f)} |")

    print(f"| Metric | {before_label} | after |")
    print("|---|---|---|")
    row("Turns", lambda m: m["items"], "{}")
    row("**Tool fired**", lambda m: m["tool_fire"]["fired"], "{}")
    row("**No tool call**", lambda m: m["tool_fire"]["no_call"], "{}")
    row("Tool-fire rate", lambda m: m["tool_fire"]["rate_pct"], "{:.1f}%")
    row("Error items scored", lambda m: m["detection"]["error_items"], "{}")
    row("**Conditional recall**", lambda m: m["detection"]["recall_pct"], "{:.1f}%")
    row("**Overall recall**", lambda m: m["detection"]["overall_recall_pct"], "{:.1f}%")
    row("Precision", lambda m: m["detection"]["precision_pct"], "{:.1f}%")
    row("False-positive rate", lambda m: m["false_positives"]["rate_pct"], "{:.1f}%")
    row("Latency median / p95", lambda m: f"{m['latency_ms']['median']} / {m['latency_ms']['p95']}", "{} ms")

    print()
    for label, m in ((before_label, before), ("after", after)):
        if m["tool_fire"]["no_call_ids"]:
            print(f"{label} no-call ids: {', '.join(m['tool_fire']['no_call_ids'])}")
        if m["detection"]["missed_ids"]:
            print(f"{label} missed ids (tool fired): {', '.join(m['detection']['missed_ids'])}")


if __name__ == "__main__":
    sys.exit(main())
