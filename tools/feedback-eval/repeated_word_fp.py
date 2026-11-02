#!/usr/bin/env python3
"""Count repeated-word (stutter) false positives in a live-eval results file.

A stutter FP is a reported span whose only effect is removing one occurrence
of an adjacent repeated word ("the the" -> "the"). Production drops these via
IsStutterCorrection (backend/internal/gemini/correction_filter.go); the
harness scores raw model spans, so this script replays the same shape check
over saved runs to make the fix's FP number explicit.

Usage:
    python3 repeated_word_fp.py runs/hard-v1/results.jsonl [runs/baseline-v1/results.jsonl ...]
"""
import json
import re
import sys

WORD = re.compile(r"[a-z0-9']+")


def tokens(s):
    return WORD.findall((s or '').lower())


def is_stutter_span(span):
    """'orig->corr' is a stutter fix iff dropping one copy of an adjacent
    repeated word in orig reproduces corr and changes nothing else."""
    if '->' not in span:
        return False
    orig, _, corr = span.partition('->')
    ot, ct = tokens(orig), tokens(corr)
    if len(ot) != len(ct) + 1 or not ot or not ct:
        return False
    rep = ''
    for i in range(1, len(ot)):
        if ot[i] == ot[i - 1]:
            rep = ot[i]
            break
    if not rep:
        return False
    for i, w in enumerate(ot):
        if w != rep:
            continue
        if ot[:i] + ot[i + 1:] == ct:
            return True
    return False


def main(paths):
    total_fp = 0
    for path in paths:
        n = fps = stutters = 0
        stutter_ids = []
        for line in open(path):
            line = line.strip()
            if not line:
                continue
            r = json.loads(line)
            n += 1
            if r.get('false_positive'):
                fps += 1
            for span in r.get('reported_spans') or []:
                if is_stutter_span(span):
                    stutters += 1
                    stutter_ids.append((r.get('id'), span, bool(r.get('false_positive'))))
        total_fp += stutters
        print(f'{path}: {n} turns, {fps} FPs, {stutters} stutter-FP spans {stutter_ids}')
    print(f'TOTAL stutter-FP spans: {total_fp}')


if __name__ == '__main__':
    if len(sys.argv) < 2:
        sys.exit('usage: repeated_word_fp.py <results.jsonl> [...]')
    main(sys.argv[1:])
