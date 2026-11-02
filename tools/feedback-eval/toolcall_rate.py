#!/usr/bin/env python3
"""Report the tool-fire rate for one or more saved eval runs.

The metric that was missing from the first audit pass. A turn with no tool call
is not a wrong verdict — the feedback step never ran — so it is counted here
and excluded from detection scores in metrics.py.

    python3 tools/feedback-eval/toolcall_rate.py \
        tools/feedback-eval/runs/baseline-v1/results.jsonl \
        tools/feedback-eval/runs/v2-final/results.jsonl
"""
import json
import sys

import metrics


def main(paths):
    if not paths:
        print("usage: toolcall_rate.py <results.jsonl> [...]", file=sys.stderr)
        return 2
    for path in paths:
        rows = [json.loads(l) for l in open(path, encoding="utf-8") if l.strip()]
        tf = metrics.tool_fire(rows)
        print(path)
        print(
            f"  turns: {tf['total']}  tool fired: {tf['fired']} ({tf['rate_pct']:.1f}%)"
            f"  no tool call: {tf['no_call']} ({100 - tf['rate_pct']:.1f}%)"
        )
        if tf["no_call_ids"]:
            print(f"  ids: {', '.join(tf['no_call_ids'])}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
