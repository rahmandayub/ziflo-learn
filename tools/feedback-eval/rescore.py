#!/usr/bin/env python3
"""Re-score a saved feedback-eval run against the corpus gold labels.

Thin wrapper over metrics.py: use this after correcting a gold label, or after
editing the scoring rule. No model calls, no quota, so a label fix never forces
a full re-run.

    python3 tools/feedback-eval/rescore.py \
        --corpus tools/feedback-eval/corpus.jsonl \
        --results tools/feedback-eval/runs/baseline-v1/results.jsonl
"""
import argparse
import sys

import metrics


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--corpus", required=True)
    ap.add_argument("--results", required=True)
    ap.add_argument("--json", action="store_true")
    a = ap.parse_args()

    m = metrics.analyse_files(a.corpus, a.results)
    if a.json:
        import json
        print(json.dumps(m, indent=2, sort_keys=True))
    else:
        print(metrics.render_text(m))


if __name__ == "__main__":
    sys.exit(main())
