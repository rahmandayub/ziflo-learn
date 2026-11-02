#!/usr/bin/env python3
"""Show the v2 enhancement block for chosen item ids.

Named `show_enhancement.py`, not `inspect.py`: a module named `inspect` in this
directory shadows the standard library's `inspect`, which breaks `unittest` and
anything else that imports it while this is the working directory. The bug was
found when `make eval-test` crashed inside unittest's own import.

    python3 show_enhancement.py runs/v2-final/results.jsonl U01,C02
"""
import json
import sys

path = sys.argv[1]
ids = set(sys.argv[2].split(",")) if len(sys.argv) > 2 else set()

for line in open(path, encoding="utf-8"):
    line = line.strip()
    if not line:
        continue
    r = json.loads(line)
    if ids and r["id"] not in ids:
        continue
    payload = json.loads(r["payload"]) if r.get("payload") else {}
    print(f"== {r['id']} | {r.get('scenario')} | {r.get('text')}")
    if not payload:
        print("   NO TOOL CALL (reliability failure, not a detection miss)")
        print()
        continue
    print(f"   status: {payload.get('status')}")
    print(f"   register: {payload.get('register')}")
    print(f"   naturalness: {payload.get('naturalness')}")
    print(f"   praise: {payload.get('praise')}")
    print(f"   priority: {payload.get('priority_item')}")
    for a in payload.get("alternatives") or []:
        print(f"   - [{a.get('register')}] {a.get('text')}")
        if a.get("when_to_use"):
            print(f"       when: {a['when_to_use']}")
        if a.get("why_better"):
            print(f"       why:  {a['why_better']}")
    print()
