#!/usr/bin/env python3
"""LLM judge for enhancement-suggestion quality, using RUBRIC.md.

Scores each suggestion on five independent axes (1-5). The judge never sees the
gold label, so it cannot be rewarded for agreeing with the corpus.

    # score a saved v2 run
    python3 judge.py --results runs/v2-final/results.jsonl \
        --corpus corpus.jsonl --out judge-v2.jsonl

    # also write a human-review sheet for calibration
    python3 judge.py --results ... --corpus ... --human-sample 20 \
        --human-csv human-review.csv

Requires GEMINI_API_KEY. Results are cached by (item id, alternative text) in
--cache so re-running after a report tweak does not re-spend quota.

Design notes
------------
- One request per alternative, not per turn: a turn with two alternatives is
  two independent judgements, and averaging them hides a bad one.
- Temperature 0 and a JSON response schema, so a rerun is comparable.
- The judge is told it is grading, not rewriting, and is told that a high score
  is not the default. Unguarded judges drift to 4-5.
"""
import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.request

RUBRIC_VERSION = "1"

AXES = [
    "appropriateness",
    "naturalness",
    "meaning_preserved",
    "level_appropriate",
    "explanation_clarity",
]

JUDGE_PROMPT = """You are grading one English-teaching suggestion on five independent axes.

You are NOT rewriting it. You are NOT being asked whether it is the only correct
answer. Score what is in front of you.

Learner's original sentence: {original}
Situation: {scenario}
Learner level: {level}
Register this alternative claims to be: {register}
The alternative: {text}
When to use it (the system's claim): {when_to_use}
Why it is better (the system's claim): {why_better}

Score each axis 1-5 using these anchors. Do not default to 4 or 5: a 5 means
you cannot suggest a better version on that axis.

appropriateness  (fit to this situation and formality)
  5 exactly right for this scenario  4 usable, slightly off tone
  3 wrong register but understandable  2 clearly wrong register  1 inappropriate
naturalness  (would a native speaker say this?)
  5 exactly this  4 natural  3 stiff/bookish  2 non-native  1 ungrammatical
meaning_preserved  (does it still say what the learner meant?)
  5 identical  4 small nuance shift  3 noticeable drift  2 changed  1 different sentence
level_appropriate  (is this within reach at the stated level?)
  5 perfectly pitched  4 slightly easy/hard  3 noticeably off  2 far off  1 unusable
explanation_clarity  (does why_better/when_to_use actually explain?)
  5 names the specific improvement and situation  4 clear but vague
  3 generic  2 vague or restates  1 missing/wrong/circular

Return JSON only, exactly this shape:
{{"appropriateness":n,"naturalness":n,"meaning_preserved":n,"level_appropriate":n,"explanation_clarity":n,"note":"one short sentence naming the biggest weakness, or 'none'"}}
"""


def load_jsonl(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(l) for l in f if l.strip()]


def suggestions_of(row):
    """Every alternative on a turn, as (register, text, when, why)."""
    out = []
    for a in row.get("alternatives") or []:
        if not isinstance(a, dict):
            continue
        text = (a.get("text") or "").strip()
        if not text:
            continue
        out.append({
            "register": a.get("register") or "",
            "text": text,
            "when_to_use": a.get("when_to_use") or "",
            "why_better": a.get("why_better") or "",
        })
    return out


def call_judge(api_key, model, prompt, retries=2):
    body = {
        "contents": [{"role": "user", "parts": [{"text": prompt}]}],
        "generationConfig": {
            "temperature": 0,
            "responseMimeType": "application/json",
            "responseSchema": {
                "type": "OBJECT",
                "properties": {
                    **{a: {"type": "INTEGER"} for a in AXES},
                    "note": {"type": "STRING"},
                },
                "required": AXES + ["note"],
            },
        },
    }
    url = (
        f"https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent"
        f"?key={urllib.parse.quote(api_key)}"
    )
    data = json.dumps(body).encode()
    last = None
    for attempt in range(retries + 1):
        req = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                payload = json.loads(resp.read())
            text = payload["candidates"][0]["content"]["parts"][0]["text"]
            parsed = json.loads(text)
            for a in AXES:
                v = int(parsed.get(a, 0))
                parsed[a] = max(1, min(5, v))
            return parsed, None
        except urllib.error.HTTPError as e:
            last = f"HTTP {e.code}: {e.read()[:200].decode('utf-8', 'replace')}"
            if e.code == 429:
                time.sleep(5 * (attempt + 1))
                continue
            break
        except Exception as e:  # noqa: BLE001 - surface any parse/transport error
            last = str(e)
            time.sleep(1)
    return None, last


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--results", required=True, help="results.jsonl from an eval run")
    ap.add_argument("--corpus", required=True, help="corpus.jsonl for scenario/level")
    ap.add_argument("--out", required=True, help="judged output (.jsonl)")
    ap.add_argument("--model", default=os.environ.get("ZIFLO_JUDGE_MODEL", "gemini-3.5-flash"))
    ap.add_argument("--limit", type=int, default=0, help="judge at most N suggestions")
    ap.add_argument("--cache", default="", help="cache file; defaults to <out>.cache.jsonl")
    ap.add_argument("--human-sample", type=int, default=0,
                    help="also write a human-review CSV with this many random suggestions")
    ap.add_argument("--human-csv", default="", help="path for the human-review sheet")
    ap.add_argument("--seed", type=int, default=7, help="sampling seed for the human sheet")
    ap.add_argument("--pace", type=float, default=4.0,
                    help="seconds between judge requests (default 4.0, a real cadence)")
    a = ap.parse_args()

    api_key = os.environ.get("GEMINI_API_KEY", "")
    if not api_key:
        sys.exit("GEMINI_API_KEY is not set")

    corpus = {d["id"]: d for d in load_jsonl(a.corpus)}
    rows = load_jsonl(a.results)
    cache_path = a.cache or (a.out + ".cache.jsonl")
    cache = {}
    if os.path.exists(cache_path):
        for c in load_jsonl(cache_path):
            cache[(c["id"], c["text"])] = c

    todo = []
    for r in rows:
        g = corpus.get(r.get("id"))
        if not g:
            continue
        for s in suggestions_of(r):
            key = (r["id"], s["text"])
            if key not in cache:
                todo.append((r, g, s))
    if a.limit:
        todo = todo[:a.limit]

    print(f"{len(todo)} suggestions to judge ({len(cache)} cached)")

    judged = []
    last_call = 0.0
    with open(cache_path, "a", encoding="utf-8") as cache_f:
        for i, (r, g, s) in enumerate(todo, 1):
            # Pace requests. Without this the judge outruns the same
            # tokens-per-minute ceiling the eval harness hit, and a 429 gets
            # recorded as a judge failure instead of a pacing problem.
            if last_call:
                wait = a.pace - (time.time() - last_call)
                if wait > 0:
                    time.sleep(wait)
            prompt = JUDGE_PROMPT.format(
                original=g["text"], scenario=g.get("scenario", ""), level=g.get("level", ""),
                register=s["register"], text=s["text"],
                when_to_use=s["when_to_use"] or "(none given)",
                why_better=s["why_better"] or "(none given)",
            )
            parsed, err = call_judge(api_key, a.model, prompt)
            last_call = time.time()
            rec = {
                "id": r["id"], "text": s["text"], "register": s["register"],
                "scenario": g.get("scenario", ""), "level": g.get("level", ""),
                "original": g["text"], "judge_model": a.model, "rubric_version": RUBRIC_VERSION,
                "error": err,
                **(parsed or {}),
            }
            if parsed and err:
                # Never cache a retryable failure as a verdict.
                parsed = None
            if parsed:
                rec["mean"] = round(sum(parsed[ax] for ax in AXES) / len(AXES), 2)
                cache_f.write(json.dumps(rec, ensure_ascii=False) + "\n")
                cache_f.flush()
            judged.append(rec)
            status = "ok" if parsed else f"FAIL {err}"
            print(f"  [{i}/{len(todo)}] {r['id']:5} mean={rec.get('mean', '-')} {status}")

    all_recs = list(cache.values()) + [j for j in judged if j.get("error")]
    with open(a.out, "w", encoding="utf-8") as f:
        for rec in all_recs:
            f.write(json.dumps(rec, ensure_ascii=False) + "\n")

    ok = [r for r in all_recs if not r.get("error")]
    if ok:
        print("\n| Axis | mean | n |")
        print("|---|---|---|")
        for ax in AXES:
            vals = [r[ax] for r in ok if ax in r]
            if vals:
                print(f"| {ax} | {sum(vals) / len(vals):.2f} | {len(vals)} |")
        means = [r["mean"] for r in ok if "mean" in r]
        print(f"| **overall** | **{sum(means) / len(means):.2f}** | {len(means)} |")
        # Discrimination check. A judge that scores everything 5 is not
        # measuring quality, it is agreeing with the generator. Report the
        # spread, not just the mean.
        distinct = {r.get("mean") for r in ok if "mean" in r}
        high = [r for r in ok if r.get("mean", 0) >= 4.8]
        print(f"\ndistinct mean scores: {len(distinct)} ({sorted(distinct)})")
        print(f"scoring >= 4.8: {len(high)}/{len(ok)}")
        if len(ok) >= 10 and len(high) / len(ok) > 0.7:
            print("WARNING: the judge is scoring almost everything at the ceiling.")
            print("  That is not evidence of quality; it usually means the judge")
            print("  shares the generator's blind spots. Calibrate against the")
            print("  human sheet before quoting these numbers.")

        low = [r for r in ok if r.get("mean", 5) < 3]
        print(f"\nsuggestions scoring < 3.0: {len(low)}/{len(ok)}")
        for r in low[:10]:
            print(f"  {r['id']:5} mean={r['mean']} [{r['register']}] {r['text'][:60]}")

    if a.human_sample:
        if not a.human_csv:
            sys.exit("--human-sample needs --human-csv")
        import csv
        import random
        random.seed(a.seed)
        pool = ok[:]
        random.shuffle(pool)
        sample = pool[: a.human_sample]
        # The human columns are blank on purpose: this sheet is for a person to
        # fill in without seeing the judge's numbers first.
        with open(a.human_csv, "w", newline="", encoding="utf-8") as f:
            w = csv.writer(f)
            w.writerow([
                "item_id", "scenario", "level", "original", "register", "alternative",
                "when_to_use", "why_better",
                "human_appropriateness", "human_naturalness", "human_meaning_preserved",
                "human_level_appropriate", "human_explanation_clarity", "human_note",
                "judge_appropriateness", "judge_naturalness", "judge_meaning_preserved",
                "judge_level_appropriate", "judge_explanation_clarity", "judge_mean",
            ])
            for r in sample:
                w.writerow([
                    r["id"], r["scenario"], r["level"], r["original"], r["register"], r["text"],
                    "", "", "", "", "", "", "",
                    r.get("appropriateness", ""), r.get("naturalness", ""),
                    r.get("meaning_preserved", ""), r.get("level_appropriate", ""),
                    r.get("explanation_clarity", ""), r.get("mean", ""),
                ])
        print(f"\nwrote human-review sheet: {a.human_csv} ({len(sample)} suggestions)")
        print("Human columns are blank; judge columns are on the right so you can")
        print("fill the left first and compare afterwards.")


if __name__ == "__main__":
    main()
