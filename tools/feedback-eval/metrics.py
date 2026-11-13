#!/usr/bin/env python3
"""Canonical metric computation for a saved feedback-eval run.

This is the single definition of every number the eval reports. `rescore.py`,
`compare.py`, `compare_conditional.py` and `make_report.py` all read their
metrics from here so the same run can never produce two different recall
figures depending on which script you opened.

The one rule that matters most: **a turn where the tool never fired is a
reliability failure, not a detection miss.** It is counted in `tool_fire` and
excluded from recall/precision. Mixing the two is what made an earlier pass
report "preposition recall 43%" when the real bug was an empty payload.

    python3 metrics.py --corpus corpus.jsonl --results runs/baseline-v1/results.jsonl
    python3 metrics.py --corpus corpus.jsonl --results ... --json   # machine-readable

Latency percentiles use the nearest-rank method on the sorted sample
(index round((n-1)*q)), matching the Go harness.
"""
import argparse
import json
import statistics


# ---------------------------------------------------------------------------
# Matching
# ---------------------------------------------------------------------------

def norm(s):
    return (s or "").strip().lower()


def overlaps(reported, gold):
    """Word-overlap match, identical to spansOverlap in live_eval_test.go.

    The model may legitimately narrow a phrase to the word that changes
    ("that you come" -> "you come"), so exact string equality under-counts.
    """
    r, g = norm(reported), norm(gold)
    if not r or not g:
        return False
    if g in r or r in g:
        return True
    r_words = set(r.split())
    g_words = set(g.split())
    if r_words & g_words:
        return True
    return any(len(w) > 2 and w in r for w in g.split())


def load_jsonl(path):
    out = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line:
                out.append(json.loads(line))
    return out


def tool_fire(rows):
    """Tool-fire counts for one run, independent of the gold labels.

    Exposed separately because toolcall_rate.py needs this number without a
    corpus, and because two call sites computing it two ways is exactly how
    the report and the script drifted apart by 0.1pp before.
    """
    no_call = [r.get("id") for r in rows if ("tool_called" in r and not r["tool_called"]) or not r.get("payload")]
    return {
        "total": len(rows),
        "fired": len(rows) - len(no_call),
        "no_call": len(no_call),
        "no_call_ids": no_call,
        # Percentages are rounded once, here, and never re-rounded downstream.
        "rate_pct": round(_pct(len(rows) - len(no_call), len(rows)), 1),
    }


# ---------------------------------------------------------------------------
# Per-run analysis
# ---------------------------------------------------------------------------

def _pct(n, d):
    return 100.0 * n / d if d else 0.0


def _percentile(sorted_vals, q):
    if not sorted_vals:
        return 0
    idx = round((len(sorted_vals) - 1) * q)
    return sorted_vals[idx]


def analyse(rows, gold_by_id):
    """Compute every metric for one run.

    Returns a dict with a `by_group` breakdown and a flat set of scalars, so
    both the JSON baseline and the Markdown table read from the same values.
    """
    m = {
        "total": 0,
        "tool_fired": 0,
        "no_call": 0,
        "error_items": 0,
        "gold_error_items": 0,
        "detected": 0,
        "clean_items": 0,
        "clean_items_total": 0,
        "false_pos_items": 0,
        "reported_spans": 0,
        "valid_spans": 0,
        "suggest_items": 0,
        "suggest_covered": 0,
        "alt_turns": 0,
        "alt_total": 0,
        "alt_expected": 0,
        "alt_expected_covered": 0,
        "alt_no_expected": 0,
        "alt_false_trigger": 0,
        "reg_mismatch": 0,
        "reg_mismatch_no_alt": 0,
        "reg_mismatch_ok": 0,
        "validator_failures": 0,
        "retries": 0,
        "turns_with_retry": 0,
        "missing_fields": 0,
        "missed_ids": [],
        "no_call_ids": [],
        "lat": [],
        "by_category": {},
        "missed_by_category": {},
        "by_group": {},
        "tool_fire_by_group": {},
        # Items whose gold label a native speaker could dispute. They are
        # scored but reported separately: averaging them into the headline
        # would let an arguable label move a number that looks objective.
        "uncertain_items": 0,
        "uncertain_error_items": 0,
        "uncertain_detected": 0,
        "uncertain_false_pos": 0,
        # Spans the corpus adjudicates as acceptable even though they are not
        # in gold.errors. They are true positives for precision and must not
        # be counted as false positives on clean items.
        "adjudicated_spans": 0,
        "adjudicated_items": 0,
        "translation_expected": 0,
        "translation_covered": 0,
        "translation_missing": 0,
    }

    # Denominators come from the corpus, not from the rows: a turn with no tool
    # call is still a real learner turn and still belongs in the denominator.
    seen = set()
    for r in rows:
        g = gold_by_id.get(r.get("id"))
        if g is None or r.get("id") in seen:
            continue
        seen.add(r.get("id"))
        uncertain = bool(g["gold"].get("uncertain"))
        if uncertain:
            m["uncertain_items"] += 1
        if g["gold"].get("has_error"):
            m["gold_error_items"] += 1
            if uncertain:
                m["uncertain_error_items"] += 1
        else:
            m["clean_items_total"] += 1

    for r in rows:
        g = gold_by_id.get(r.get("id"))
        if g is None:
            continue
        group = str(r.get("id", "?"))[:1]
        m["total"] += 1
        m["by_group"].setdefault(group, {"total": 0, "no_call": 0, "error": 0, "detected": 0})
        m["by_group"][group]["total"] += 1

        # --- reliability, first and separately -------------------------------
        if ("tool_called" in r and not r["tool_called"]) or not r.get("payload"):
            m["no_call"] += 1
            m["no_call_ids"].append(r["id"])
            m["by_group"][group]["no_call"] += 1
            continue
        m["tool_fired"] += 1

        if r.get("latency_ms"):
            m["lat"].append(r["latency_ms"])
        if r.get("retry_count"):
            m["turns_with_retry"] += 1
            m["retries"] += int(r["retry_count"])
        if r.get("validator_failure"):
            m["validator_failures"] += 1
        if r.get("missing_fields"):
            m["missing_fields"] += 1

        spans = [s.split("->", 1)[0] for s in (r.get("reported_spans") or [])]
        m["reported_spans"] += len(spans)

        gold = g["gold"]
        # Gold errors plus adjudicated alternatives ("suggest you take",
        # "was"/"were"). Both are valid findings; only gold.errors drives recall
        # denominators.
        acceptable = g.get("acceptable") or []
        candidates = list(gold.get("errors", [])) + list(acceptable)
        is_uncertain = bool(gold.get("uncertain"))
        if gold.get("has_error"):
            m["error_items"] += 1
            m["by_group"][group]["error"] += 1
            hit = any(overlaps(s, e["span"]) for s in spans for e in candidates)
            if is_uncertain and hit:
                m["uncertain_detected"] += 1
            if hit:
                m["detected"] += 1
                m["by_group"][group]["detected"] += 1
            else:
                m["missed_ids"].append(r["id"])
            for e in gold.get("errors", []):
                cat = e.get("category", "other")
                m["by_category"][cat] = m["by_category"].get(cat, 0) + 1
                if not hit:
                    m["missed_by_category"][cat] = m["missed_by_category"].get(cat, 0) + 1
            valid = [s for s in spans if any(overlaps(s, e["span"]) for e in candidates)]
            m["valid_spans"] += len(valid)
            extra = sum(
                1 for s in valid if not any(overlaps(s, e["span"]) for e in gold.get("errors", []))
            )
            m["adjudicated_spans"] += extra
            if extra:
                m["adjudicated_items"] += 1
        else:
            m["clean_items"] += 1
            adjudicated = [s for s in spans if any(overlaps(s, e["span"]) for e in acceptable)]
            unjustified = len(spans) - len(adjudicated)
            m["valid_spans"] += len(adjudicated)
            m["adjudicated_spans"] += len(adjudicated)
            if adjudicated:
                m["adjudicated_items"] += 1
            if unjustified or (not spans and r.get("status") == "corrected"):
                m["false_pos_items"] += 1
                if is_uncertain:
                    m["uncertain_false_pos"] += 1

        if gold.get("should_suggest"):
            m["suggest_items"] += 1
            if r.get("suggestion"):
                m["suggest_covered"] += 1

        alts = r.get("alternatives") or []
        if alts:
            m["alt_turns"] += 1
            m["alt_total"] += len(alts)
            # Beginner/Intermediate alternatives must carry an Indonesian
            # translation_id. Advanced learners are English-only by design.
            level = (r.get("level") or g.get("level") or "").strip().lower()
            if level in ("beginner", "intermediate"):
                m["translation_expected"] += 1
                missing = [a for a in alts if not str(a.get("translation_id") or "").strip()]
                m["translation_missing"] += len(missing)
                if not missing:
                    m["translation_covered"] += 1

        # Alternative expectations: coverage when gold expects an alternative,
        # and false-trigger when gold says no alternative is needed (e.g. friends casual).
        expected_alts = bool(g.get("register"))
        if expected_alts:
            m["alt_expected"] += 1
            if alts:
                m["alt_expected_covered"] += 1
        elif not gold.get("has_error"):
            m["alt_no_expected"] += 1
            if alts:
                m["alt_false_trigger"] += 1

        # Register mismatch enforcement. Only meaningful when the payload has a
        # register field at all, i.e. on v2. On v1 both counters stay zero,
        # which is the honest reading, not a pass.
        if r.get("register_match") is False:
            m["reg_mismatch"] += 1
            if alts:
                m["reg_mismatch_ok"] += 1
            else:
                m["reg_mismatch_no_alt"] += 1

    m["lat"].sort()
    m["scored"] = m["tool_fired"]

    recall = _pct(m["detected"], m["error_items"])
    precision = _pct(m["valid_spans"], m["reported_spans"])
    f1 = (2 * precision * recall / (precision + recall) / 100) if (precision + recall) else 0.0
    certain_gold = m["gold_error_items"] - m["uncertain_error_items"]
    certain_detected = m["detected"] - m["uncertain_detected"]

    return {
        "items": m["total"],
        "tool_fire": {
            "fired": m["tool_fired"],
            "no_call": m["no_call"],
            # One decimal, one rounding step, so this figure equals what
            # toolcall_rate.py prints for the same file.
            "rate_pct": round(_pct(m["tool_fired"], m["total"]), 1),
            "no_call_ids": m["no_call_ids"],
        },
        "detection": {
            # Two denominators, both stated. Conditional = the model's quality
            # when it answered. Overall = what the learner actually received,
            # which folds in every turn the tool never fired on. Reporting only
            # the conditional number hides a pipeline bug; reporting only the
            # overall number sends engineers to fix the prompt instead.
            "error_items": m["error_items"],
            "gold_error_items": m["gold_error_items"],
            "detected": m["detected"],
            "recall_pct": round(recall, 2),
            "reported_spans": m["reported_spans"],
            "valid_spans": m["valid_spans"],
            "precision_pct": round(precision, 2),
            "f1": round(f1, 4),
            "overall_recall_pct": _pct(m["detected"], m["gold_error_items"]),
            # The gate figure: dispute-prone gold labels are excluded from the
            # denominator and numerator so an arguable label cannot move it.
            "certain_overall_recall_pct": _pct(certain_detected, certain_gold),
            "certain_gold_error_items": certain_gold,
            "adjudicated_spans": m["adjudicated_spans"],
            "adjudicated_items": m["adjudicated_items"],
            "missed_ids": m["missed_ids"],
        },
        "false_positives": {
            # Denominator is every clean item in the corpus, not only the ones
            # that got scored: a turn with no tool call cannot be a false
            # positive, so excluding it would flatter the rate.
            "clean_items": m["clean_items_total"],
            "clean_items_scored": m["clean_items"],
            "items": m["false_pos_items"],
            "rate_pct": _pct(m["false_pos_items"], m["clean_items_total"]),
        },
        "suggestions": {
            "needed": m["suggest_items"],
            "covered": m["suggest_covered"],
            "coverage_pct": _pct(m["suggest_covered"], m["suggest_items"]),
        },
        "enhancement": {
            "turns_with_alternatives": m["alt_turns"],
            "alternatives_total": m["alt_total"],
            "register_mismatch": m["reg_mismatch"],
            "register_mismatch_ok": m["reg_mismatch_ok"],
            "register_mismatch_without_alternative": m["reg_mismatch_no_alt"],
            "alternative_expected": m["alt_expected"],
            "alternative_covered": m["alt_expected_covered"],
            "alternative_coverage_pct": _pct(m["alt_expected_covered"], m["alt_expected"]),
            "alternative_not_expected": m["alt_no_expected"],
            "alternative_false_trigger": m["alt_false_trigger"],
            "alternative_false_trigger_pct": _pct(m["alt_false_trigger"], m["alt_no_expected"]),
            "coverage_pct": _pct(m["reg_mismatch_ok"], m["reg_mismatch"]),
            # B/I turns whose alternatives all carry an Indonesian translation.
            "translation_turns": m["translation_expected"],
            "translation_covered": m["translation_covered"],
            "translation_coverage_pct": _pct(m["translation_covered"], m["translation_expected"]),
            "translation_missing_alternatives": m["translation_missing"],
        },
        "reliability": {
            "retries": m["retries"],
            "turns_with_retry": m["turns_with_retry"],
            "retry_rate_pct": _pct(m["turns_with_retry"], m["tool_fired"]),
            "validator_failures": m["validator_failures"],
            "validator_failure_rate_pct": _pct(m["validator_failures"], m["tool_fired"]),
            "missing_fields": m["missing_fields"],
        },
        "latency_ms": {
            "n": len(m["lat"]),
            "median": int(statistics.median(m["lat"])) if m["lat"] else 0,
            "p95": int(_percentile(m["lat"], 0.95)),
            "max": max(m["lat"]) if m["lat"] else 0,
        },
        "uncertain": {
            # Reported, never folded into the headline. A label two native
            # speakers would argue about is not evidence.
            "items": m["uncertain_items"],
            "error_items": m["uncertain_error_items"],
            "detected": m["uncertain_detected"],
            "false_positives": m["uncertain_false_pos"],
        },
        "by_category": {
            cat: {
                "items": total,
                "missed": m["missed_by_category"].get(cat, 0),
                "recall_pct": round(_pct(total - m["missed_by_category"].get(cat, 0), total), 1),
            }
            for cat, total in sorted(m["by_category"].items())
        },
        "by_group": {
            grp: {
                **v,
                "tool_fire_pct": round(_pct(v["total"] - v["no_call"], v["total"]), 1),
                "recall_pct": round(_pct(v["detected"], v["error"]), 1) if v["error"] else None,
            }
            for grp, v in sorted(m["by_group"].items())
        },
    }


def analyse_files(corpus_path, results_path):
    gold = {d["id"]: d for d in load_jsonl(corpus_path)}
    return analyse(load_jsonl(results_path), gold)


# ---------------------------------------------------------------------------
# Text rendering
# ---------------------------------------------------------------------------

def render_text(m):
    tf, det = m["tool_fire"], m["detection"]
    lines = [
        f"items                     {m['items']}",
        "",
        "RELIABILITY (before any quality number)",
        f"  tool fired               {tf['fired']}/{m['items']} = {tf['rate_pct']:.1f}%",
        f"  no tool call             {tf['no_call']}/{m['items']} = {100 - tf['rate_pct']:.1f}%"
        + (f"  ({', '.join(tf['no_call_ids'])})" if tf["no_call_ids"] else ""),
        "",
        "DETECTION (conditional on the tool firing)",
        f"  error items              {det['error_items']} scored / {det['gold_error_items']} in corpus",
        f"  recall (conditional)     {det['detected']}/{det['error_items']} = {det['recall_pct']:.1f}%",
        f"  recall (overall)         {det['detected']}/{det['gold_error_items']} = {det['overall_recall_pct']:.1f}%",
        # Gate figure. Raw overall recall stays above it, because disputed
        # labels are reported but never averaged into the headline.
        f"  recall (certain-only)    {det['detected'] - m['uncertain']['detected']}/{det['certain_gold_error_items']}"
        f" = {det['certain_overall_recall_pct']:.1f}%",
        f"  reported spans           {det['reported_spans']}",
        f"  precision                {det['valid_spans']}/{det['reported_spans']} = {det['precision_pct']:.1f}%"
        + (f"  ({det['adjudicated_spans']} adjudicated)" if det["adjudicated_spans"] else ""),
        f"  F1                       {det['f1']:.3f}",
        "",
        "FALSE POSITIVES",
        f"  clean items              {m['false_positives']['clean_items']} in corpus"
        f" ({m['false_positives']['clean_items_scored']} scored)",
        f"  flagged                  {m['false_positives']['items']} = {m['false_positives']['rate_pct']:.1f}%",
        "",
        "SUGGESTIONS / ENHANCEMENT",
        f"  scaffolding coverage     {m['suggestions']['covered']}/{m['suggestions']['needed']} = {m['suggestions']['coverage_pct']:.1f}%",
        f"  alternative coverage     {m['enhancement']['alternative_covered']}/{m['enhancement']['alternative_expected']} = {m['enhancement']['alternative_coverage_pct']:.1f}%",
        f"  alt false-trigger        {m['enhancement']['alternative_false_trigger']}/{m['enhancement']['alternative_not_expected']} = {m['enhancement']['alternative_false_trigger_pct']:.1f}%",
        f"  translation coverage     {m['enhancement']['translation_covered']}/{m['enhancement']['translation_turns']} = {m['enhancement']['translation_coverage_pct']:.1f}%"
        + (f"  ({m['enhancement']['translation_missing_alternatives']} alternatives missing translation_id)"
           if m["enhancement"]["translation_missing_alternatives"] else ""),
        f"  turns w/ alternatives    {m['enhancement']['turns_with_alternatives']} ({m['enhancement']['alternatives_total']} total)",
        f"  register mismatches      {m['enhancement']['register_mismatch']} "
        f"({m['enhancement']['register_mismatch_without_alternative']} without alternative)",
        "",
        "PIPELINE RELIABILITY",
        f"  retry rate               {m['reliability']['turns_with_retry']}/{tf['fired']} = {m['reliability']['retry_rate_pct']:.1f}%",
        f"  validator failures       {m['reliability']['validator_failures']} = {m['reliability']['validator_failure_rate_pct']:.1f}%",
        "",
        "LATENCY (tool-fired turns)",
        f"  median / p95 / max       {m['latency_ms']['median']} / {m['latency_ms']['p95']} / {m['latency_ms']['max']} ms",
    ]
    if det["missed_ids"]:
        lines.append(f"\nmissed ids (tool fired, span missed)  {', '.join(det['missed_ids'])}")
    lines.append("\nrecall by category")
    for cat, v in m["by_category"].items():
        lines.append(f"  {cat:<20} {v['items'] - v['missed']}/{v['items']} = {v['recall_pct']:.0f}%")
    u = m["uncertain"]
    if u["items"]:
        lines.append(
            f"\nuncertain gold labels    {u['items']} items "
            f"({u['error_items']} with error, {u['detected']} detected; "
            f"{u['false_positives']} clean items flagged) -- excluded from headline claims")
    lines.append("\ntool fire by group")
    for grp, v in m["by_group"].items():
        lines.append(f"  {grp:<20} {v['total'] - v['no_call']}/{v['total']} = {v['tool_fire_pct']:.0f}%")
    return "\n".join(lines)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--corpus", required=True)
    ap.add_argument("--results", required=True)
    ap.add_argument("--json", action="store_true", help="emit machine-readable JSON")
    ap.add_argument("--out", help="write output to this path instead of stdout")
    a = ap.parse_args()

    m = analyse_files(a.corpus, a.results)
    text = json.dumps(m, indent=2, sort_keys=True) if a.json else render_text(m)
    if a.out:
        with open(a.out, "w", encoding="utf-8") as f:
            f.write(text + "\n")
        print(f"wrote {a.out}")
    else:
        print(text)


if __name__ == "__main__":
    main()
