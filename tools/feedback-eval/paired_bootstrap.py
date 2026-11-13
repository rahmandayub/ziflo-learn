#!/usr/bin/env python3
"""Paired latency bootstrap for two interleaved/same-corpus runs.

Pairs rows by corpus item id across two results.jsonl files and reports the
v2 - v1 delta in p50/p95 with bootstrap confidence intervals, overall and per
gold-error bucket. Items whose latency is missing or zero on either side are
dropped from the pair set and listed, because a no-call turn has no latency to
compare.

Usage:
    python3 paired_bootstrap.py --v1-run runs/v1-combined-live/results.jsonl \
                                --v2-run runs/v2-combined-5s/results.jsonl

Latency uses each row's `latency_ms` (the Layer-1 correction call). Percentiles
are nearest-rank, matching eval_report.py and the Go harness.
"""
import argparse
import json
import math
import random
import statistics


def load_rows(path):
    rows = {}
    with open(path, encoding='utf-8') as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            r = json.loads(line)
            rid = r.get('id')
            if rid:
                rows[rid] = r
    return rows


def gold_bucket(row):
    gold = row.get('gold') or {}
    n = len(gold.get('errors') or [])
    if n == 0:
        return '0'
    if n == 1:
        return '1'
    return '2+'


def nearest_rank(sorted_vals, q):
    if not sorted_vals:
        return 0
    idx = round((len(sorted_vals) - 1) * q)
    idx = max(0, min(idx, len(sorted_vals) - 1))
    return sorted_vals[idx]


def percentile_ci(samples, lo=2.5, hi=97.5):
    s = sorted(samples)
    if not s:
        return (0.0, 0.0)
    a = nearest_rank(s, lo / 100.0)
    b = nearest_rank(s, hi / 100.0)
    return (a, b)


def bootstrap_delta(v1, v2, b, seed, q):
    """Bootstrap CI for the paired percentile delta, resampling pairs."""
    rnd = random.Random(seed)
    n = len(v1)
    deltas = []
    for _ in range(b):
        idx = [rnd.randrange(n) for _ in range(n)]
        a = sorted(v1[i] for i in idx)
        c = sorted(v2[i] for i in idx)
        deltas.append(nearest_rank(c, q) - nearest_rank(a, q))
    deltas.sort()
    return nearest_rank(deltas, 0.025), nearest_rank(deltas, 0.975)


def analyse(name, pairs, b, seed):
    if not pairs:
        print(f"\n--- {name}: no pairs ---")
        return
    v1 = [p[1] for p in pairs]
    v2 = [p[2] for p in pairs]
    n = len(v1)
    p50_1 = nearest_rank(sorted(v1), 0.50)
    p95_1 = nearest_rank(sorted(v1), 0.95)
    p50_2 = nearest_rank(sorted(v2), 0.50)
    p95_2 = nearest_rank(sorted(v2), 0.95)
    d50 = p50_2 - p50_1
    d95 = p95_2 - p95_1
    pct95 = (d95 / p95_1 * 100.0) if p95_1 else 0.0
    print(f"\n--- {name} (n={n}) ---")
    print(f"v1: p50={p50_1} ms, p95={p95_1} ms")
    print(f"v2: p50={p50_2} ms, p95={p95_2} ms")
    print(f"delta p50: {d50:+d} ms | delta p95: {d95:+d} ms ({pct95:+.1f}%)")
    if n >= 20:
        ci50 = bootstrap_delta(v1, v2, b, seed, 0.50)
        ci95 = bootstrap_delta(v1, v2, b, seed, 0.95)
        print(f"bootstrap 95% CI (B={b}, seed={seed}): p50 [{ci50[0]:+d}, {ci50[1]:+d}] ms | p95 [{ci95[0]:+d}, {ci95[1]:+d}] ms")
        print(f"p95 gate (<= +10%): {'PASS' if pct95 <= 10.0 else 'FAIL'}")
    else:
        print(f"bootstrap CI withheld: n={n} < 20")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--v1-run', required=True)
    ap.add_argument('--v2-run', required=True)
    ap.add_argument('--bootstrap', type=int, default=10000)
    ap.add_argument('--seed', type=int, default=42)
    a = ap.parse_args()

    v1 = load_rows(a.v1_run)
    v2 = load_rows(a.v2_run)

    pairs = []
    dropped = []
    for rid in sorted(set(v1) & set(v2)):
        l1 = v1[rid].get('latency_ms') or 0
        l2 = v2[rid].get('latency_ms') or 0
        if l1 <= 0 or l2 <= 0:
            dropped.append((rid, l1, l2))
            continue
        pairs.append((rid, int(l1), int(l2), gold_bucket(v1[rid])))

    print(f"v1 rows={len(v1)} v2 rows={len(v2)} paired={len(pairs)} dropped={len(dropped)}")
    if dropped:
        print(f"dropped (id, v1_ms, v2_ms): {dropped}")

    analyse("overall", pairs, a.bootstrap, a.seed)
    for bucket in ('0', '1', '2+'):
        analyse(f"gold errors {bucket}", [p for p in pairs if p[3] == bucket], a.bootstrap, a.seed)

    v1_all = sorted(p[1] for p in pairs)
    v2_all = sorted(p[2] for p in pairs)
    if v1_all:
        print(f"\nmeans: v1={statistics.mean(v1_all):.1f} ms v2={statistics.mean(v2_all):.1f} ms")


if __name__ == '__main__':
    main()
