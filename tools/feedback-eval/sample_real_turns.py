#!/usr/bin/env python3
"""Sample real learner turns and produce an anonymized labeling sheet.

The synthetic corpus was written by the same agent that built the feedback
system, so it cannot tell us how the system behaves on real learners. This
script is the path to real data.

Where the data comes from
-------------------------
This repo stores no server-side transcripts (by design: the logger's deny-list
drops text, transcripts and payloads). The only durable record of a real turn
is the browser's own "saved corrections" list, in localStorage under
`ziflo.savedCorrections`, which a learner populated by tapping save.

So the supported inputs are:
  1. `--input <file>`  a JSON export of that localStorage key, or any JSON array
     of objects carrying at least `original`/`text`.
  2. `--input -`       read that JSON from stdin.

If neither is given the script prints how to produce the export and exits 0.
It does not scrape, guess at a database, or invent data.

Anonymization
-------------
Applied before anything is written:
  - emails, phone numbers (intl and local), URLs, @handles, IBAN/card-like
    digit runs, and postcodes are replaced with typed placeholders
  - any token matching a name list derived from the input itself (capitalized
    words that are not sentence-initial and not in a small stoplist) is
    replaced with [NAME]
  - a configurable list of known learner identifiers via --names
  - everything is trimmed and length-capped

This is best-effort pattern scrubbing, not a guarantee. The output is written
to a gitignored path and the script refuses to write into the repo tree unless
--force is passed. **Review the sheet before sharing it.**

    python3 sample_real_turns.py --input ~/saved.json --n 100 \
        --out real-data/labeling-sheet.csv

    python3 sample_real_turns.py --input saved.json --n 50 --dry-run
"""
import argparse
import csv
import json
import os
import random
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(os.path.dirname(HERE))

# Order matters: email before the generic digit rules, URL before handles.
PATTERNS = [
    (re.compile(r"\b[\w.+-]+@[\w-]+\.[\w.]+\b"), "[EMAIL]"),
    (re.compile(r"\bhttps?://\S+|\bwww\.\S+"), "[URL]"),
    (re.compile(r"\+\d[\d\s().-]{7,}\d"), "[PHONE]"),
    (re.compile(r"\b0\d{2,3}[\s-]?\d{3,4}[\s-]?\d{3,4}\b"), "[PHONE]"),
    (re.compile(r"\b\d{4}[\s-]?\d{4}[\s-]?\d{4}[\s-]?\d{4}\b"), "[CARD]"),
    (re.compile(r"\b[A-Z]{2}\d{2}[A-Z0-9]{10,30}\b"), "[IBAN]"),
    (re.compile(r"(?<!\w)@[A-Za-z0-9_]{2,30}\b"), "[HANDLE]"),
    (re.compile(r"\b\d{5}(?:-\d{4})?\b"), "[POSTCODE]"),
]

# Sentence-initial words are capitalized for grammar reasons, not because they
# are names, so they are excluded from the inferred-name pass.
STOPWORDS = {
    "i", "the", "a", "an", "my", "we", "you", "he", "she", "it", "they", "this",
    "that", "there", "here", "so", "but", "and", "or", "if", "when", "because",
    "yes", "no", "okay", "ok", "well", "oh", "hi", "hello", "thanks", "thank",
    "yesterday", "today", "tomorrow", "monday", "tuesday", "wednesday",
    "thursday", "friday", "saturday", "sunday", "january", "february", "march",
    "april", "may", "june", "july", "august", "september", "october",
    "november", "december", "english", "indonesian", "jakarta", "indonesia",
    "i'm", "it's", "that's", "what", "how", "why", "who", "where", "can",
    "could", "would", "should", "do", "does", "did", "is", "are", "was",
    "were", "have", "has", "had", "will", "not", "don't", "doesn't", "didn't",
}


def scrub(text, extra_names):
    """Replace PII patterns and inferred names. Returns (clean, n_redactions)."""
    n = 0
    out = text
    for pat, repl in PATTERNS:
        out, k = pat.subn(repl, out)
        n += k
    for name in extra_names:
        if not name:
            continue
        out, k = re.subn(rf"\b{re.escape(name)}\b", "[NAME]", out)
        n += k
    return out, n


def infer_names(texts, limit=200):
    """Capitalized words that are not sentence-initial and not stopwords.

    Deliberately conservative: a word only becomes a candidate if it is
    capitalized mid-sentence at least once. Over-redaction is cheaper than
    leaking a name, so a false positive here is acceptable.
    """
    counts = {}
    for t in texts:
        for m in re.finditer(r"\b[A-Z][a-z]{2,}\b", t):
            word = m.group(0)
            if m.start() == 0:
                continue  # sentence-initial
            if word.lower() in STOPWORDS:
                continue
            counts[word] = counts.get(word, 0) + 1
    ranked = sorted(counts.items(), key=lambda kv: (-kv[1], kv[0]))
    return [w for w, _ in ranked[:limit]]


def extract_turns(data):
    """Pull candidate learner utterances out of a few plausible shapes."""
    if isinstance(data, dict):
        for key in ("savedCorrections", "saved", "items", "turns"):
            if isinstance(data.get(key), list):
                data = data[key]
                break
    if not isinstance(data, list):
        return []
    out = []
    for row in data:
        if not isinstance(row, dict):
            continue
        text = row.get("original") or row.get("text") or row.get("utterance")
        if not isinstance(text, str) or not text.strip():
            continue
        out.append({
            "text": text.strip(),
            "scenario": str(row.get("scenario") or ""),
            "level": str(row.get("level") or ""),
            "category": str(row.get("category") or ""),
        })
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--input", help="JSON export file, or '-' for stdin")
    ap.add_argument("--n", type=int, default=100, help="how many turns to sample")
    ap.add_argument("--out", default="real-data/labeling-sheet.csv")
    ap.add_argument("--names", default="", help="comma-separated known names to scrub")
    ap.add_argument("--seed", type=int, default=11)
    ap.add_argument("--dry-run", action="store_true", help="print stats, write nothing")
    ap.add_argument("--force", action="store_true", help="allow writing inside the repo tree")
    a = ap.parse_args()

    if not a.input:
        print(__doc__)
        print("No --input given. To produce an export, run this in the app's browser console:")
        print('  copy(JSON.stringify(localStorage.getItem("ziflo.savedCorrections")))')
        print("then paste it into a file and pass it with --input <file>.")
        return 0

    if a.input == "-":
        raw = sys.stdin.read()
    else:
        with open(a.input, encoding="utf-8") as f:
            raw = f.read()
    try:
        data = json.loads(raw)
    except json.JSONDecodeError:
        # localStorage values are often a JSON string containing JSON.
        data = json.loads(json.loads(raw))

    turns = extract_turns(data)
    if not turns:
        print("No learner utterances found in the input. Expected objects with "
              "'original' or 'text'.", file=sys.stderr)
        return 1

    extra_names = [n.strip() for n in a.names.split(",") if n.strip()]
    inferred = infer_names([t["text"] for t in turns])
    names = sorted(set(extra_names) | set(inferred))

    random.seed(a.seed)
    sample = turns if len(turns) <= a.n else random.sample(turns, a.n)

    rows = []
    redactions = 0
    for t in sample:
        clean, k = scrub(t["text"], names)
        redactions += k
        rows.append({
            "turn_id": "",
            "utterance_anonymized": clean[:500],
            "scenario": t["scenario"][:120],
            "level": t["level"][:40],
            # Blank on purpose: a human fills these in.
            "has_error": "",
            "error_spans": "",
            "should_suggest": "",
            "register_ok": "",
            "annotator_note": "",
        })

    print(f"turns in input      {len(turns)}")
    print(f"sampled             {len(rows)}")
    print(f"names scrubbed      {len(names)} ({', '.join(names[:8])}{'...' if len(names) > 8 else ''})")
    print(f"pattern redactions  {redactions}")
    print(f"output              {a.out}")

    if a.dry_run:
        print("\n--dry-run: nothing written. First three rows:")
        for r in rows[:3]:
            print("  ", json.dumps(r, ensure_ascii=False))
        return 0

    out_path = a.out if os.path.isabs(a.out) else os.path.join(os.getcwd(), a.out)
    real = os.path.realpath(out_path)
    if real.startswith(os.path.realpath(REPO_ROOT) + os.sep) and not a.force:
        # The repo's .gitignore covers real-data/ and *.review.csv, but a typo
        # must not be able to drop learner text into a tracked directory.
        allowed = real.startswith(os.path.join(os.path.realpath(HERE), "real-data") + os.sep)
        if not allowed and not real.endswith(".review.csv"):
            sys.exit(
                f"refusing to write learner data to {out_path}\n"
                "Use tools/feedback-eval/real-data/... or pass --force if you are sure."
            )

    os.makedirs(os.path.dirname(out_path) or ".", exist_ok=True)
    with open(out_path, "w", newline="", encoding="utf-8") as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0].keys()))
        w.writeheader()
        w.writerows(rows)
    print(f"\nwrote {out_path}")
    print("This file contains learner text. It is gitignored, and it is NOT")
    print("anonymized with certainty: read it before sharing it with anyone.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
