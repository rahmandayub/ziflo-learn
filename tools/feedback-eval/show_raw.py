#!/usr/bin/env python3
"""Print the raw payload for item ids from an eval run."""
import json
import sys

path = sys.argv[1]
ids = sys.argv[2].split(",")
for line in open(path, encoding="utf-8"):
    r = json.loads(line)
    if r["id"] not in ids:
        continue
    print(f"== {r['id']} | {r['text']}")
    print(f"   reported: {r['reported_spans']}")
    print(f"   payload: {(r.get('payload') or '')[:700]}")
    print()
