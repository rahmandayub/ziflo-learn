#!/usr/bin/env python3
"""Regenerate report.html from saved eval runs.

The report used to be hand-written HTML with numbers pasted in, which meant it
could silently disagree with the data. This script derives every figure from
the run files through metrics.py, so regenerating after a re-run cannot drift.

    python3 tools/feedback-eval/make_report.py                 # default runs
    python3 tools/feedback-eval/make_report.py \
        --run v1=runs/baseline-v1/results.jsonl \
        --run v2=runs/v2-final/results.jsonl

Writes tools/feedback-eval/report.html (gitignored). Exits non-zero if a named
run file is missing, so a broken path cannot produce a report of zeros.
"""
import argparse
import html
import os
import sys

import metrics

HERE = os.path.dirname(os.path.abspath(__file__))

DEFAULT_RUNS = [
    ("v1", "runs/baseline-v1/results.jsonl"),
    ("v2", "runs/v2-final/results.jsonl"),
]

# Metric rows: (label, accessor path, format, higher-is-better-or-None)
ROWS = [
    ("Tool-fire rate", ("tool_fire", "rate_pct"), "{:.1f}%", True),
    ("Turns with no tool call", ("tool_fire", "no_call"), "{}", False),
    ("Recall — conditional on the tool firing", ("detection", "recall_pct"), "{:.1f}%", True),
    ("Recall — overall (includes no-call turns)", ("detection", "overall_recall_pct"), "{:.1f}%", True),
    ("Precision", ("detection", "precision_pct"), "{:.1f}%", True),
    ("F1", ("detection", "f1"), "{:.3f}", True),
    ("False-positive rate on clean items", ("false_positives", "rate_pct"), "{:.1f}%", False),
    ("Suggestion coverage", ("suggestions", "coverage_pct"), "{:.1f}%", True),
    ("Register-mismatch coverage", ("enhancement", "coverage_pct"), "{:.1f}%", True),
    ("Turns offering alternatives", ("enhancement", "turns_with_alternatives"), "{}", None),
    ("Retry rate", ("reliability", "retry_rate_pct"), "{:.1f}%", False),
    ("Validator failure rate", ("reliability", "validator_failure_rate_pct"), "{:.1f}%", False),
    ("Latency median (tool-fired turns)", ("latency_ms", "median"), "{} ms", False),
    ("Latency p95", ("latency_ms", "p95"), "{} ms", False),
]

CSS = """
:root {
  --paper:#F6F7F9; --surface:#FFFFFF; --surface-2:#EEF0F4; --ink:#15181E;
  --ink-soft:#4B5563; --ink-faint:#7A8391; --rule:#D8DCE3; --accent:#2C3A8F;
  --accent-soft:#E7E9F7; --amber:#8A5200; --amber-soft:#FBF0DC;
  --rose:#9B1C31; --rose-soft:#FBE9EC; --green:#1D6B4F; --green-soft:#E4F3EC;
}
@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
    --paper:#101216; --surface:#171A20; --surface-2:#1F232B; --ink:#E9EBEF;
    --ink-soft:#A8B0BC; --ink-faint:#7C8593; --rule:#2C313A; --accent:#9AA8FF;
    --accent-soft:#232842; --amber:#E0A458; --amber-soft:#2A2115;
    --rose:#F08A9B; --rose-soft:#2E1A1E; --green:#6FD3A8; --green-soft:#152A22;
  }
}
* { box-sizing:border-box; }
body {
  margin:0; padding:2.5rem 1.25rem 4rem; background:var(--paper); color:var(--ink);
  font:16px/1.6 ui-sans-serif,-apple-system,"Segoe UI",Roboto,sans-serif;
  -webkit-font-smoothing:antialiased;
}
main { max-width:60rem; margin:0 auto; }
h1 { font-size:1.9rem; line-height:1.2; margin:0 0 .35rem; letter-spacing:-.02em; }
.sub { color:var(--ink-soft); margin:0 0 2rem; font-size:.95rem; }
h2 { font-size:1.1rem; margin:2.25rem 0 .75rem; letter-spacing:-.01em; }
.tablewrap { overflow-x:auto; border:1px solid var(--rule); border-radius:10px; background:var(--surface); }
table { border-collapse:collapse; width:100%; font-size:.9rem; }
th,td { text-align:left; padding:.6rem .8rem; border-bottom:1px solid var(--rule); }
th { background:var(--surface-2); font-size:.78rem; text-transform:uppercase;
     letter-spacing:.04em; color:var(--ink-soft); font-weight:600; }
tbody tr:last-child td { border-bottom:none; }
td.num { text-align:right; font-variant-numeric:tabular-nums; white-space:nowrap; }
tr.hl td { background:var(--accent-soft); font-weight:600; }
.chip { display:inline-block; padding:.1rem .45rem; border-radius:999px;
        font-size:.72rem; font-weight:700; letter-spacing:.02em; }
.c-ok { background:var(--green-soft); color:var(--green); }
.c-bad { background:var(--rose-soft); color:var(--rose); }
.c-warn { background:var(--amber-soft); color:var(--amber); }
.callout { border-left:3px solid var(--accent); background:var(--surface);
           border-radius:0 8px 8px 0; padding:1rem 1.15rem; margin:1.25rem 0; }
.callout.bad { border-left-color:var(--rose); }
.callout .hd { font-weight:700; margin-bottom:.35rem; font-size:.92rem; }
.callout p { margin:.35rem 0 0; color:var(--ink-soft); font-size:.9rem; }
.chart { margin:1.25rem 0; }
.bar-row { display:grid; grid-template-columns:3.5rem 1fr 5rem;
           align-items:center; gap:.7rem; margin:.4rem 0; font-size:.85rem; }
.bar-track { background:var(--surface-2); border-radius:6px; height:1.5rem; overflow:hidden; }
.bar-fill { height:100%; border-radius:6px; background:var(--accent); }
.bar-fill.f-alt { background:var(--green); }
.val { text-align:right; font-variant-numeric:tabular-nums; color:var(--ink-soft); }
.axis-note { color:var(--ink-faint); font-size:.78rem; margin:.5rem 0 0; }
code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:.85em;
       background:var(--surface-2); padding:.1em .35em; border-radius:4px; }
footer { margin-top:3rem; padding-top:1.25rem; border-top:1px solid var(--rule);
         color:var(--ink-faint); font-size:.8rem; }
"""


def esc(s):
    return html.escape(str(s))


def get(m, path):
    for p in path:
        m = m[p]
    return m


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--run", action="append", default=[], metavar="LABEL=PATH",
                    help="run to include; repeatable. Defaults to v1/v2 baseline files.")
    ap.add_argument("--corpus", default=os.path.join(HERE, "corpus.jsonl"))
    ap.add_argument("--out", default=os.path.join(HERE, "report.html"))
    a = ap.parse_args()

    runs = []
    for spec in (a.run or [f"{lbl}={p}" for lbl, p in DEFAULT_RUNS]):
        if "=" not in spec:
            ap.error(f"--run needs LABEL=PATH, got {spec!r}")
        label, rel = spec.split("=", 1)
        path = rel if os.path.isabs(rel) else os.path.join(HERE, rel)
        if not os.path.exists(path):
            sys.exit(f"missing run file: {path}\n(run the harness first, or pass --run {label}=<path>)")
        runs.append((label, path))

    gold = {d["id"]: d for d in metrics.load_jsonl(a.corpus)}
    data = [(label, metrics.analyse(metrics.load_jsonl(path), gold)) for label, path in runs]

    head = "".join(f"<th>{esc(lbl)}</th>" for lbl, _ in data)
    body = []
    for label, path, fmt, hib in ROWS:
        cells = []
        for _, m in data:
            cells.append(f"<td class='num'>{esc(fmt.format(get(m, path)))}</td>")
        body.append(f"<tr><td>{esc(label)}</td>{''.join(cells)}</tr>")

    # Highlight the tool-fire row: it changes what every other row means.
    if body:
        body[0] = body[0].replace("<tr>", "<tr class='hl'>", 1)

    total = data[0][1]["items"]
    bars = []
    for label, m in data:
        alt = m["enhancement"]["turns_with_alternatives"]
        pct = 100.0 * alt / total if total else 0
        bars.append(
            f"<div class='bar-row'><span>{esc(label)}</span>"
            f"<div class='bar-track'><div class='bar-fill f-alt' style='width:{pct:.1f}%'></div></div>"
            f"<span class='val'>{alt} / {total}</span></div>"
        )

    # Per-run reliability detail, which the table can only summarise.
    notes = []
    for label, m in data:
        tf = m["tool_fire"]
        if tf["no_call_ids"]:
            notes.append(
                f"<p><strong>{esc(label)}</strong> — no tool call on "
                f"{tf['no_call']} turn(s): <code>{esc(', '.join(tf['no_call_ids']))}</code>. "
                f"These are reliability failures, not detection misses.</p>"
            )
        if m["detection"]["missed_ids"]:
            notes.append(
                f"<p><strong>{esc(label)}</strong> — tool fired but no span matched: "
                f"<code>{esc(', '.join(m['detection']['missed_ids']))}</code>.</p>"
            )

    uncertain_rows = []
    for label, m in data:
        u = m.get("uncertain") or {}
        if u.get("items"):
            uncertain_rows.append(
                f"<tr><td>{esc(label)}</td><td class='num'>{u['items']}</td>"
                f"<td class='num'>{u['error_items']}</td><td class='num'>{u['detected']}</td>"
                f"<td class='num'>{u['false_positives']}</td></tr>"
            )
    if uncertain_rows:
        uncertain_block = (
            "<div class='tablewrap'><table><thead><tr><th>Run</th>"
            "<th>Items</th><th>With error</th><th>Detected</th><th>Clean but flagged</th>"
            "</tr></thead><tbody>" + "".join(uncertain_rows) + "</tbody></table></div>"
            "<p class='axis-note'>Counted, not folded in: these labels a native"
            " speaker could dispute, so they are excluded from headline claims.</p>"
        )
    else:
        uncertain_block = "<p>No item in these corpora is marked uncertain.</p>"

    doc = f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Feedback Eval Report</title>
<style>{CSS}</style>
</head>
<body>
<main>
  <h1>Feedback evaluation report</h1>
  <p class="sub">Generated from saved run files by <code>make_report.py</code>.
  {total} synthetic utterances. Every figure below is derived from the run
  payloads; nothing is hand-entered.</p>

  <div class="callout bad">
    <div class="hd">Read the first row before any other</div>
    <p>A turn where <code>report_learning_feedback</code> never fired is a
    <em>reliability</em> failure, not a detection miss. Recall below is therefore
    reported twice: conditional on the tool running (model quality) and overall
    (what the learner actually received).</p>
  </div>

  <div class="callout bad">
    <div class="hd">These labels are biased, and the bias is known</div>
    <p>The corpus utterances and their gold labels were written by the same agent
    that built the feedback system. That makes this a regression test, not a
    benchmark: it over-represents errors the prompt was tuned to catch, and it
    cannot show how the system behaves on phrasing nobody anticipated.</p>
    <p>Remaining risks: <strong>(1)</strong> labels encode the builder's
    intuitions about correctness, so a defensible alternative is scored as a
    miss; <strong>(2)</strong> the error distribution is not the learners';
    <strong>(3)</strong> no item comes from real speech with real disfluency;
    <strong>(4)</strong> items marked <code>uncertain</code> are counted but
    reported separately, and a label two native speakers would argue about is
    not evidence either way.</p>
    <p>Mitigation in progress: <code>corpus-hard.jsonl</code> adds adversarial
    cases, and <code>REAL-DATA.md</code> is the path to a human-labelled set.
    Until that exists, treat every number here as an upper bound on quality.</p>
  </div>

  <h2>Metrics</h2>
  <div class="tablewrap">
    <table>
      <thead><tr><th>Metric</th>{head}</tr></thead>
      <tbody>{''.join(body)}</tbody>
    </table>
  </div>

  <h2>Turns offering a better way to say the same sentence</h2>
  <div class="chart" role="img" aria-label="Bar chart of turns offering an alternative wording">
    {''.join(bars)}
    <p class="axis-note">Scale 0–{total} turns. A zero bar means the schema has
    no field to carry an alternative, not that every sentence was already ideal.</p>
  </div>

  <h2>Uncertain gold labels</h2>
  {uncertain_block}

  <h2>Reliability detail</h2>
  {''.join(notes) or '<p>No tool-call failures in these runs.</p>'}

  <footer>
    Regenerate with <code>python3 tools/feedback-eval/make_report.py</code>.
    Corpus: <code>tools/feedback-eval/corpus.jsonl</code>. Raw payloads stay in
    the gitignored <code>runs/</code> directory.
  </footer>
</main>
</body>
</html>
"""
    with open(a.out, "w", encoding="utf-8") as f:
        f.write(doc)
    print(f"wrote {a.out} ({len(doc)} bytes) from {len(data)} run(s)")


if __name__ == "__main__":
    sys.exit(main())
