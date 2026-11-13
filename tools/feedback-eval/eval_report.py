#!/usr/bin/env python3
"""Reproducible eval report: reads ONLY raw run files, emits every master-table number.

Each row prints its source file, row count, and the commit hash of the code
under test. The commit hash and label-file hashes are recorded in each run
summary at run start (see live_eval_test.go writeReport); this script
re-reads them and also records the current HEAD for traceability.

Usage:
    python3 eval_report.py --corpus corpus-combined.jsonl --results runs/v2-full-live/results.jsonl
    python3 eval_report.py --all   # all known runs

No hand-typed figures: anything not produced here must be labelled "assumed".
Latency percentiles use nearest-rank (index round((n-1)*q)), matching the Go
harness. Bootstrap CIs are 95% (2.5/97.5 percentiles, B=10000, seed=42).
p95 is reported only for n>=20; buckets with n<20 are listed as dropped.
"""
import argparse
import hashlib
import json
import math
import os
import re
import statistics
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))

def sha_short(path):
    h = hashlib.sha256()
    with open(path, 'rb') as f:
        for chunk in iter(lambda: f.read(65536), b''):
            h.update(chunk)
    return h.hexdigest()[:12]

def git_head():
    try:
        out = subprocess.check_output(['git', 'rev-parse', 'HEAD'], cwd=HERE, stderr=subprocess.STDOUT, text=True)
        return out.strip()
    except Exception as e:
        return f"unknown ({e})"

def run_commit(results_path):
    """Commit recorded by the harness in the sibling summary.md at run start.

    Result rows carry no provenance: the commit is written once per run to
    summary.md. Older runs predate that line, so return None for them rather
    than passing off the current checkout as the code under test.
    """
    summary = os.path.join(os.path.dirname(results_path), 'summary.md')
    try:
        with open(summary, encoding='utf-8') as f:
            for line in f:
                m = re.search(r'commit:\s*([0-9a-f]{7,40})', line)
                if m:
                    return m.group(1)[:12]
    except OSError:
        pass
    return None

def load_jsonl(path):
    rows = []
    with open(path, encoding='utf-8') as f:
        for line in f:
            line = line.strip()
            if line:
                rows.append(json.loads(line))
    return rows

def pct(n, d):
    return 100.0 * n / d if d else 0.0

def nearest_rank(sorted_vals, q):
    if not sorted_vals:
        return 0
    idx = round((len(sorted_vals) - 1) * q)
    idx = max(0, min(idx, len(sorted_vals) - 1))
    return sorted_vals[idx]

def bootstrap_ci_p50_p95(a, b, B=10000, seed=42):
    """Bootstrap CI for (p50_b - p50_a) and (p95_b - p95_a) and pct delta p95.
    Returns dict or None if n<20 for either sample (p95 unstable)."""
    import random
    if len(a) < 20 or len(b) < 20:
        return None
    rnd = random.Random(seed)
    sa = sorted(a); sb = sorted(b)
    d50, d95, pct95 = [], [], []
    n_a, n_b = len(a), len(b)
    for _ in range(B):
        ba = sorted([a[rnd.randrange(n_a)] for _ in range(n_a)])
        bb = sorted([b[rnd.randrange(n_b)] for _ in range(n_b)])
        p50a = nearest_rank(ba, 0.5); p95a = nearest_rank(ba, 0.95)
        p50b = nearest_rank(bb, 0.5); p95b = nearest_rank(bb, 0.95)
        d50.append(p50b - p50a)
        d95.append(p95b - p95a)
        pct95.append((p95b - p95a) / p95a * 100.0 if p95a else 0.0)
    def ci(x):
        s = sorted(x)
        lo = s[int(0.025 * B)]; hi = s[int(0.975 * B)]
        return (lo, hi)
    return {"d50_ci": ci(d50), "d95_ci": ci(d95), "pct95_ci": ci(pct95)}

def is_fired(r):
    # Legacy runs (baseline-v1, v2-final) predate tool_called/stop_reason:
    # payload presence is the fire signal. New runs require both.
    if 'tool_called' in r:
        return bool(r.get('tool_called')) and bool(r.get('payload'))
    return bool(r.get('payload'))

def analyse_run(corpus_path, results_path):
    corpus = {d['id']: d for d in load_jsonl(corpus_path)}
    rows = load_jsonl(results_path)
    n_rows = len(rows)
    # tool fire (legacy-compatible)
    fired = [r for r in rows if is_fired(r)]
    no_call = [r for r in rows if not is_fired(r)]
    # detection conditional
    err_scored = 0; detected = 0; missed_ids = []
    rep_spans = 0; valid_spans = 0
    clean_total = sum(1 for g in corpus.values() if not g.get('gold', {}).get('has_error'))
    clean_scored = 0; fp_items = 0; fp_ids = []
    # uncertain split
    gold_err_total = sum(1 for g in corpus.values() if g.get('gold', {}).get('has_error'))
    uncert_err_total = sum(1 for g in corpus.values() if g.get('gold', {}).get('has_error') and g.get('gold', {}).get('uncertain'))
    uncert_err_detected = 0; uncert_err_scored = 0
    # spans overlap (same as metrics.py)
    def norm(s): return (s or '').strip().lower()
    def overlaps(rep, gold):
        r, g = norm(rep), norm(gold)
        if not r or not g: return False
        if g in r or r in g: return True
        if set(r.split()) & set(g.split()): return True
        return any(len(w) > 2 and w in r for w in g.split())
    # suggestions / enhancement
    # scaffolding_coverage: next-turn stage_1/2/3 (r.suggestion) on should_suggest items
    # naturalness_alternative_coverage: alternatives present on should_suggest items
    # alternative_coverage (register-expected): alternatives present where corpus register list non-empty
    suggest_needed = 0; suggest_covered = 0; suggest_miss_ids = []
    nat_alt_needed = 0; nat_alt_covered = 0; nat_alt_miss_ids = []; nat_alt_covered_ids = []
    alt_expected = 0; alt_covered = 0; alt_expected_ids = []; alt_covered_ids = []; alt_miss_ids = []
    alt_not_expected = 0; alt_false = 0; alt_false_ids = []
    alt_turns = 0; alt_total = 0
    alt_by_group = {}
    false_by_group = {}
    adjudicated_spans = 0; adjudicated_items = 0
    translation_turns = 0; translation_covered = 0; translation_missing = 0
    reg_mismatch = 0; reg_mismatch_ok = 0
    naturalness_scores = []
    # dispatch accounting: every clean item
    clean_dispatch = []  # (id, status, dispatched, dropped, reason)
    # latency buckets by GOLD error count bucket? and by model error_count? report both, gate on gold
    lat_all = []
    lat_by_gold = {0: [], 1: [], '2+': []}
    # validator / retry
    retries = 0; turns_with_retry = 0; vfail = 0
    # per-item detail for diff
    for r in rows:
        g = corpus.get(r.get('id'))
        if g is None: continue
        gold = g.get('gold', {})
        has_err = bool(gold.get('has_error'))
        n_err_gold = len(gold.get('errors', []))
        bucket = 0 if n_err_gold == 0 else (1 if n_err_gold == 1 else '2+')
        if is_fired(r):
            if r.get('latency_ms'):
                lat_all.append(r['latency_ms'])
                lat_by_gold[bucket].append(r['latency_ms'])
            if r.get('retry_count'):
                turns_with_retry += 1
                retries += int(r['retry_count'])
            if r.get('validator_failure'):
                vfail += 1
            spans = [s.split('->', 1)[0] for s in (r.get('reported_spans') or [])]
            rep_spans += len(spans)
            # Adjudicated alternatives ("suggest you take", "was"/"were") are
            # valid findings, even though only gold.errors drives recall.
            acceptable = g.get('acceptable') or []
            candidates = list(gold.get('errors', [])) + list(acceptable)
            if has_err:
                err_scored += 1
                if gold.get('uncertain'):
                    uncert_err_scored += 1
                hit = any(overlaps(s, e['span']) for s in spans for e in candidates)
                if hit:
                    detected += 1
                    if gold.get('uncertain'):
                        uncert_err_detected += 1
                else:
                    missed_ids.append(r['id'])
                valid = [s for s in spans if any(overlaps(s, e['span']) for e in candidates)]
                valid_spans += len(valid)
                gold_spans = gold.get('errors', [])
                extra = sum(1 for s in valid if not any(overlaps(s, e['span']) for e in gold_spans))
                adjudicated_spans += extra
                if extra:
                    adjudicated_items += 1
            else:
                clean_scored += 1
                adjudicated = [s for s in spans if any(overlaps(s, e['span']) for e in acceptable)]
                unjustified = len(spans) - len(adjudicated)
                valid_spans += len(adjudicated)
                adjudicated_spans += len(adjudicated)
                if adjudicated:
                    adjudicated_items += 1
                is_fp = bool(unjustified) or (not spans and r.get('status') == 'corrected')
                if is_fp:
                    fp_items += 1; fp_ids.append(r['id'])
            # scaffolding (next-turn stage_1/2/3) vs naturalness alternatives (both on should_suggest)
            if gold.get('should_suggest'):
                suggest_needed += 1
                if r.get('suggestion'):
                    suggest_covered += 1
                else:
                    suggest_miss_ids.append(r['id'])
                nat_alt_needed += 1
                alts_for_nat = r.get('alternatives') or []
                if alts_for_nat:
                    nat_alt_covered += 1; nat_alt_covered_ids.append(r['id'])
                else:
                    nat_alt_miss_ids.append(r['id'])
            # alternatives
            alts = r.get('alternatives') or []
            if alts:
                alt_turns += 1; alt_total += len(alts)
                level = str(r.get('level') or g.get('level') or '').strip().lower()
                if level in ('beginner', 'intermediate'):
                    translation_turns += 1
                    missing = [a for a in alts if not str(a.get('translation_id') or '').strip()]
                    translation_missing += len(missing)
                    if not missing:
                        translation_covered += 1
            exp = bool(g.get('register'))
            grp = str(r.get('id', '?')[:1])
            alt_by_group.setdefault(grp, {'expected': 0, 'covered': 0, 'not_expected': 0, 'false': 0})
            false_by_group.setdefault(grp, {'fp': 0})
            if exp:
                alt_expected += 1
                alt_expected_ids.append(r['id'])
                alt_by_group[grp]['expected'] += 1
                if alts:
                    alt_covered += 1; alt_covered_ids.append(r['id'])
                    alt_by_group[grp]['covered'] += 1
                else:
                    alt_miss_ids.append(r['id'])
            elif not has_err:
                alt_not_expected += 1
                alt_by_group[grp]['not_expected'] += 1
                if alts:
                    alt_false += 1; alt_false_ids.append(r['id'])
                    alt_by_group[grp]['false'] += 1
            # register mismatch: only meaningful when enhancement executed (has_naturalness).
            # r.register_match defaults False on non-enhanced turns; counting those
            # produced the spurious 87. Raw register_match itself was derived via
            # IsRegisterAcceptable (acceptable sets, not equality) in
            # ParseEnhancementArgs when scenario/formality present.
            if r.get('has_naturalness') and r.get('register_match') is False:
                reg_mismatch += 1
                if alts:
                    reg_mismatch_ok += 1
            if r.get('has_naturalness'):
                try:
                    naturalness_scores.append(float(r.get('naturalness_score', 0)))
                except: pass
        else:
            # no-call: still counts for dispatch accounting if clean
            pass
        # dispatch accounting for clean items (based on status when fired, else reason)
        if not has_err:
            if is_fired(r):
                st = r.get('status', '')
                disp = bool(r.get('enhancement_attempted'))
                drop = bool(r.get('enhancement_dropped'))
                if not disp and not drop:
                    # not dispatched: reason is status gate (only correct dispatches under mismatch)
                    reason = f"status={st} (mismatch gate: only correct dispatches)"
                elif drop:
                    reason = "admission dropped"
                else:
                    reason = "dispatched"
                clean_dispatch.append((r['id'], st, disp, drop, reason))
            else:
                stop = r.get('stop_reason', 'no_tool')
                clean_dispatch.append((r['id'], 'no_payload', False, False, f"tool failure: {stop}"))
    # latencies sorted
    lat_all_sorted = sorted(lat_all)
    out = {
        'corpus': corpus_path, 'results': results_path,
        'n_rows': n_rows, 'n_corpus': len(corpus),
        'tool_fired': len(fired), 'no_call': len(no_call), 'no_call_ids': [r['id'] for r in no_call],
        'tool_fire_pct': round(pct(len(fired), n_rows), 1),
        'gold_errors': gold_err_total, 'err_scored': err_scored, 'detected': detected,
        'missed_ids': sorted(missed_ids),
        'recall_cond': round(pct(detected, err_scored), 2) if err_scored else 0.0,
        'recall_overall': pct(detected, gold_err_total),
        'rep_spans': rep_spans, 'valid_spans': valid_spans,
        'precision': round(pct(valid_spans, rep_spans), 2) if rep_spans else 0.0,
        'adjudicated_spans': adjudicated_spans, 'adjudicated_items': adjudicated_items,
        'f1': round(2 * pct(valid_spans, rep_spans) * pct(detected, err_scored) / (pct(valid_spans, rep_spans) + pct(detected, err_scored)) / 100, 4) if (rep_spans and err_scored and (pct(valid_spans, rep_spans) + pct(detected, err_scored))) else 0.0,
        'clean_total': clean_total, 'clean_scored': clean_scored, 'fp_items': fp_items, 'fp_ids': sorted(fp_ids),
        'fp_rate': pct(fp_items, clean_total),
        'uncertain': {'err_total': uncert_err_total, 'err_scored': uncert_err_scored, 'detected': uncert_err_detected},
        'uncertain_certain_recall_overall': pct(detected - uncert_err_detected, gold_err_total - uncert_err_total) if (gold_err_total - uncert_err_total) else 0.0,
        'suggest_needed': suggest_needed, 'suggest_covered': suggest_covered, 'suggest_miss_ids': sorted(suggest_miss_ids),
        'suggest_coverage': pct(suggest_covered, suggest_needed),
        'nat_alt_needed': nat_alt_needed, 'nat_alt_covered': nat_alt_covered,
        'nat_alt_miss_ids': sorted(nat_alt_miss_ids), 'nat_alt_covered_ids': sorted(nat_alt_covered_ids),
        'nat_alt_coverage': pct(nat_alt_covered, nat_alt_needed),
        'alt_expected': alt_expected, 'alt_covered': alt_covered, 'alt_miss_ids': sorted(alt_miss_ids),
        'alt_coverage': pct(alt_covered, alt_expected),
        'alt_not_expected': alt_not_expected, 'alt_false': alt_false, 'alt_false_ids': sorted(alt_false_ids),
        'alt_false_rate': pct(alt_false, alt_not_expected),
        'alt_turns': alt_turns, 'alt_total': alt_total,
        'translation_turns': translation_turns, 'translation_covered': translation_covered,
        'translation_coverage': pct(translation_covered, translation_turns),
        'translation_missing': translation_missing,
        'alt_by_group': alt_by_group,
        'reg_mismatch': reg_mismatch, 'reg_mismatch_ok': reg_mismatch_ok,
        'lat_n': len(lat_all_sorted),
        'lat_median': int(statistics.median(lat_all_sorted)) if lat_all_sorted else 0,
        'lat_p95': int(nearest_rank(lat_all_sorted, 0.95)) if (lat_all_sorted and len(lat_all_sorted) >= 20) else 0,
        'lat_max': max(lat_all_sorted) if lat_all_sorted else 0,
        'lat_by_gold': {str(k): {'n': len(v), 'median': int(statistics.median(v)) if v else 0, 'p95': int(nearest_rank(sorted(v), 0.95)) if len(v) >= 20 else 0, 'p95_withheld': len(v) < 20} for k, v in lat_by_gold.items()},
        'retries': retries, 'turns_with_retry': turns_with_retry, 'vfail': vfail,
        'clean_dispatch': clean_dispatch,
        'mean_naturalness': round(sum(naturalness_scores)/len(naturalness_scores), 2) if naturalness_scores else 0.0,
        'mean_tokens': round(sum(r.get('total_tokens', 0) for r in fired)/len(fired), 1) if fired else 0.0,
    }
    return out

def render_one(m, head, corpus_hash, results_hash_note="", commit=None):
    lines = []
    lines.append(f"### {m['results']}")
    provenance = f"run_commit={commit}" if commit else "run_commit=unrecorded"
    lines.append(f"source: {m['results']} (rows={m['n_rows']}) + {m['corpus']} (rows={m['n_corpus']}, sha={corpus_hash}) | {provenance} | head_at_report={head}")
    lines.append(f"tool_fire: {m['tool_fired']}/{m['n_rows']} = {m['tool_fire_pct']:.1f}% | no_call_ids={m['no_call_ids']}")
    lines.append(f"recall_cond: {m['detected']}/{m['err_scored']} = {m['recall_cond']:.2f}% | recall_overall: {m['detected']}/{m['gold_errors']} = {m['recall_overall']:.2f}% | missed={m['missed_ids']}")
    lines.append(f"certain_only_overall: {(m['detected']-m['uncertain']['detected'])}/{(m['gold_errors']-m['uncertain']['err_total'])} = {m['uncertain_certain_recall_overall']:.2f}% (uncertain err {m['uncertain']['err_total']}, scored {m['uncertain']['err_scored']}, detected {m['uncertain']['detected']})")
    lines.append(f"precision: {m['valid_spans']}/{m['rep_spans']} = {m['precision']:.2f}% | F1={m['f1']:.4f} | adjudicated_spans={m['adjudicated_spans']} items={m['adjudicated_items']}")
    lines.append(f"false_positives: {m['fp_items']}/{m['clean_total']} = {m['fp_rate']:.2f}% (scored clean {m['clean_scored']}) ids={m['fp_ids']}")
    lines.append(f"scaffolding_coverage(next-turn stage_1/2/3): {m['suggest_covered']}/{m['suggest_needed']} = {m['suggest_coverage']:.2f}% miss={m['suggest_miss_ids']}")
    lines.append(f"naturalness_alternative_coverage(alts on should_suggest): {m['nat_alt_covered']}/{m['nat_alt_needed']} = {m['nat_alt_coverage']:.2f}% miss={m['nat_alt_miss_ids']}")
    lines.append(f"alternative_coverage(register-expected): {m['alt_covered']}/{m['alt_expected']} = {m['alt_coverage']:.2f}% miss={m['alt_miss_ids']}")
    lines.append(f"translation_coverage(B/I alternatives): {m['translation_covered']}/{m['translation_turns']} = {m['translation_coverage']:.2f}% missing_alternatives={m['translation_missing']}")
    lines.append(f"alternative_false_trigger: {m['alt_false']}/{m['alt_not_expected']} = {m['alt_false_rate']:.2f}% ids={m['alt_false_ids']}")
    lines.append(f"alternative_by_group: {json.dumps(m['alt_by_group'], sort_keys=True)}")
    lines.append(f"alternatives_total: {m['alt_total']} turns_with_alts={m['alt_turns']} reg_mismatch={m['reg_mismatch']} reg_mismatch_ok={m['reg_mismatch_ok']} mean_naturalness={m['mean_naturalness']}")
    lines.append(f"latency: n={m['lat_n']} median={m['lat_median']} p95={m['lat_p95']} max={m['lat_max']} by_gold={json.dumps(m['lat_by_gold'], sort_keys=True)}")
    # p95 gate: only if n>=20
    if m['lat_n'] >= 20:
        lines.append(f"latency_p95_valid: yes (n>=20, nearest-rank)")
    else:
        lines.append(f"latency_p95_valid: NO (n={m['lat_n']} <20, p95 withheld)")
    lines.append(f"reliability: retries={m['retries']} turns_with_retry={m['turns_with_retry']} validator_failures={m['vfail']} mean_tokens={m['mean_tokens']}")
    lines.append(f"dispatch_clean: attempted={sum(1 for _,_,d,_,_ in m['clean_dispatch'] if d)} dropped={sum(1 for _,_,_,dr,_ in m['clean_dispatch'] if dr)} total_clean={len(m['clean_dispatch'])}")
    for cid, st, disp, drop, reason in sorted(m['clean_dispatch']):
        lines.append(f"  clean {cid}: status={st} dispatched={disp} dropped={drop} reason={reason}")
    return "\n".join(lines)

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--corpus', default=None)
    ap.add_argument('--results', default=None)
    ap.add_argument('--all', action='store_true')
    ap.add_argument('--json', action='store_true', help='emit the analysed run(s) as JSON')
    a = ap.parse_args()
    head = git_head()
    pairs = []
    if a.all:
        repo_root = os.path.dirname(os.path.dirname(HERE)) if os.path.basename(HERE) == 'feedback-eval' else os.getcwd()
        # HERE is tools/feedback-eval; repo_root is project root
        if os.path.basename(HERE) == 'feedback-eval':
            repo_root = os.path.dirname(os.path.dirname(HERE))
        else:
            repo_root = os.getcwd()
        pairs = [
            (os.path.join(repo_root, "tools/feedback-eval/corpus-combined.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/v2-full-live/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus-combined.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/v1-combined-live/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus-combined.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/v2-combined-5s/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/baseline-v1/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/v2-final/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/phase6-v1/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/phase6-v2/results.jsonl")),
            (os.path.join(repo_root, "tools/feedback-eval/corpus.jsonl"), os.path.join(repo_root, "tools/feedback-eval/runs/phase6-v2-fixed/results.jsonl")),
        ]
        pairs = [(c, r) for c, r in pairs if os.path.exists(c) and os.path.exists(r)]
    elif a.corpus and a.results:
        pairs = [(a.corpus, a.results)]
    else:
        print("pass --corpus X --results Y or --all", file=sys.stderr)
        sys.exit(2)
    if a.json:
        out = []
        for c, r in pairs:
            try:
                ch = sha_short(c)
            except Exception as e:
                ch = f"missing ({e})"
            m = analyse_run(c, r)
            m['corpus_sha'] = ch
            m['run_commit'] = run_commit(r)
            m['head_at_report'] = head
            out.append(m)
        print(json.dumps(out, indent=2, sort_keys=True))
        return

    print(f"# eval-report (HEAD={head})")
    print(f"# each row below is computed from raw files only; no hand-typed figures")
    for c, r in pairs:
        try:
            ch = sha_short(c)
        except Exception as e:
            ch = f"missing ({e})"
        m = analyse_run(c, r)
        print(render_one(m, head, ch, commit=run_commit(r)))
        print("")

if __name__ == '__main__':
    main()
