#!/usr/bin/env python3
"""
Converts task-1554.log into a raw usageMetadata JSONL file for audit verification.
Includes per-turn prompt, candidates (total - prompt), total, model, and item metadata.
"""

import json
import re

log_path = "tools/feedback-eval/runs/tokens-live.log"
corpus_path = "tools/feedback-eval/corpus.jsonl"
out_path = "tools/feedback-eval/runs/tokens-live.jsonl"

items = {}
with open(corpus_path, "r") as f:
    for line in f:
        line = line.strip()
        if not line:
            continue
        obj = json.loads(line)
        items[obj["id"]] = obj

with open(log_path, "r") as f:
    log_text = f.read()

# Pattern for baseline
p_base = re.compile(r"\[Baseline\s+(\d+)/\d+\]\s+ID=([A-Z0-9]+)\s+prompt=(\d+)\s+cand=\s*(\d+)\s+total=(\d+)\s+\|\s+setupComplete=(.*)")
# Pattern for repair
p_repair = re.compile(r"\[Repair\s+(\d+)/\d+\]\s+ID=([A-Z0-9]+)\s+Turn2Prompt=(\d+)\s+\(delta=([+-]\d+)\)\s+Cand=\s*(\d+)\s+Turn2Total=(\d+)\s+\(T1 Total=(\d+)\)")

records = []

for m in p_base.finditer(log_text):
    idx = int(m.group(1))
    item_id = m.group(2)
    prompt = int(m.group(3))
    raw_cand = int(m.group(4))
    total = int(m.group(5))
    setup_resp = m.group(6)
    cand_calc = total - prompt
    
    meta = items.get(item_id, {})
    rec = {
        "run_id": "task-2031",
        "index": idx,
        "type": "baseline_clean",
        "item_id": item_id,
        "text": meta.get("text", ""),
        "scenario": meta.get("scenario", ""),
        "gold_has_error": meta.get("gold", {}).get("has_error", False),
        "prompt_tokens": prompt,
        "candidate_tokens": cand_calc,
        "raw_candidates_token_count": raw_cand,
        "total_tokens": total,
        "model": "models/gemini-3.8-live",
        "transport": "WebSocket Live API (BidiGenerateContent)",
        "setup_complete_response": setup_resp,
    }
    records.append(rec)

for m in p_repair.finditer(log_text):
    idx = int(m.group(1))
    item_id = m.group(2)
    prompt = int(m.group(3))
    delta_prompt = int(m.group(4))
    raw_cand = int(m.group(5))
    total = int(m.group(6))
    t1_total = int(m.group(7))
    cand_calc = total - prompt

    meta = items.get(item_id, {})
    rec = {
        "run_id": "task-2031",
        "index": idx,
        "type": "forced_repair",
        "item_id": item_id,
        "text": meta.get("text", ""),
        "scenario": meta.get("scenario", ""),
        "gold_has_error": meta.get("gold", {}).get("has_error", False),
        "prompt_tokens": prompt,
        "delta_prompt_vs_turn1": delta_prompt,
        "turn1_total_tokens": t1_total,
        "candidate_tokens": cand_calc,
        "raw_candidates_token_count": raw_cand,
        "total_tokens": total,
        "model": "models/gemini-3.8-live",
        "transport": "WebSocket Live API (BidiGenerateContent)",
        "repair_nature": "forced_violation (RuleMismatchNeedsAlternative injected)",
    }
    records.append(rec)

with open(out_path, "w") as f:
    for r in records:
        f.write(json.dumps(r) + "\n")

print(f"Wrote {len(records)} records to {out_path}")
