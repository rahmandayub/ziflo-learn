#!/usr/bin/env python3
"""
Paired latency bootstrap analysis:
- Parses the 60 paired samples from the live interleaved measurement on models/gemini-3.8-live over Live WebSocket.
- Identifies the 58 valid pairs (excluding G10 and S09 tool omissions).
- Computes nearest-rank percentiles:
    p50: 29th value of 58
    p95: 56th value of 58 (ceil(0.95 * 58) = 56)
- Runs bootstrap resampling (N=5000 resamples) to compute 95% confidence intervals for:
    Delta p50 (v2 - v1)
    Delta p95 (v2 - v1)
    Percentage Delta p95 ((p95_v2 - p95_v1) / p95_v1 * 100)
- Performs error-count bucket breakdown (0 errors vs 1 error).
- Evaluates the +10% p95 gate overall and per bucket.
"""

import math
import re
import numpy as np

log_path = "/home/rahmandayub/.gemini/antigravity/brain/d03f2ae4-f79e-4776-a35b-8cd321a261eb/.system_generated/tasks/task-1456.log"

with open(log_path, "r") as f:
    lines = f.readlines()

pattern = re.compile(r"ID=(\w+)\s+text_len=(\d+)\s+errs=(\d+)\s+\|\s+v1=(\d+)ms\s+v2=(\d+)ms")

data = []
omissions = []

for line in lines:
    m = pattern.search(line)
    if m:
        item_id = m.group(1)
        text_len = int(m.group(2))
        errs = int(m.group(3))
        v1 = int(m.group(4))
        v2 = int(m.group(5))
        if v2 == 0:
            omissions.append({"id": item_id, "v1": v1, "errs": errs, "reason": "spoke_no_tool (tool omitted on v2)"})
        else:
            data.append({"id": item_id, "text_len": text_len, "errs": errs, "v1": v1, "v2": v2})

n = len(data)
print(f"Total pairs parsed: {n} valid pairs, {len(omissions)} omissions")
print(f"Omissions: {omissions}")

v1_all = np.array([d["v1"] for d in data])
v2_all = np.array([d["v2"] for d in data])

def nearest_rank_p50(arr):
    s = np.sort(arr)
    idx = int(math.ceil(0.50 * len(s))) - 1
    return s[idx]

def nearest_rank_p95(arr):
    s = np.sort(arr)
    idx = int(math.ceil(0.95 * len(s))) - 1
    return s[idx]

p50_v1 = nearest_rank_p50(v1_all)
p95_v1 = nearest_rank_p95(v1_all)
p50_v2 = nearest_rank_p50(v2_all)
p95_v2 = nearest_rank_p95(v2_all)

print(f"\nOverall (n={n}):")
print(f"v1: p50 = {p50_v1} ms (index {int(math.ceil(0.50*n))}), p95 = {p95_v1} ms (index {int(math.ceil(0.95*n))})")
print(f"v2: p50 = {p50_v2} ms (index {int(math.ceil(0.50*n))}), p95 = {p95_v2} ms (index {int(math.ceil(0.95*n))})")
delta_p50 = p50_v2 - p50_v1
delta_p95 = p95_v2 - p95_v1
pct_p95 = (p95_v2 - p95_v1) / p95_v1 * 100
print(f"Delta p50: {delta_p50:+d} ms")
print(f"Delta p95: {delta_p95:+d} ms ({pct_p95:+.1f}%) [Gate: <= +10%]")

# Bootstrap N=5000
np.random.seed(42)
B = 5000
boot_d_p50 = []
boot_d_p95 = []
boot_pct_p95 = []

for _ in range(B):
    indices = np.random.choice(n, size=n, replace=True)
    b_v1 = v1_all[indices]
    b_v2 = v2_all[indices]
    bp50_1 = nearest_rank_p50(b_v1)
    bp50_2 = nearest_rank_p50(b_v2)
    bp95_1 = nearest_rank_p95(b_v1)
    bp95_2 = nearest_rank_p95(b_v2)
    boot_d_p50.append(bp50_2 - bp50_1)
    boot_d_p95.append(bp95_2 - bp95_1)
    boot_pct_p95.append((bp95_2 - bp95_1) / bp95_1 * 100)

ci_d_p50 = np.percentile(boot_d_p50, [2.5, 97.5])
ci_d_p95 = np.percentile(boot_d_p95, [2.5, 97.5])
ci_pct_p95 = np.percentile(boot_pct_p95, [2.5, 97.5])

print(f"\nBootstrap 95% CIs (B={B} resamples):")
print(f"Delta p50: [{ci_d_p50[0]:+.1f} ms, {ci_d_p50[1]:+.1f} ms]")
print(f"Delta p95: [{ci_d_p95[0]:+.1f} ms, {ci_d_p95[1]:+.1f} ms]")
print(f"Delta p95 (%): [{ci_pct_p95[0]:+.1f}%, {ci_pct_p95[1]:+.1f}%]")

# Per-bucket analysis
# Bucket 0: 0 errors
# Bucket 1: 1 error
# Bucket 2+: 2+ errors
bucket_0 = [d for d in data if d["errs"] == 0]
bucket_1 = [d for d in data if d["errs"] == 1]
bucket_multi = [d for d in data if d["errs"] >= 2]

def analyze_bucket(name, b_data):
    k = len(b_data)
    if k == 0:
        return
    v1_b = np.array([d["v1"] for d in b_data])
    v2_b = np.array([d["v2"] for d in b_data])
    p50_1 = nearest_rank_p50(v1_b)
    p95_1 = nearest_rank_p95(v1_b)
    p50_2 = nearest_rank_p50(v2_b)
    p95_2 = nearest_rank_p95(v2_b)
    d_p50 = p50_2 - p50_1
    d_p95 = p95_2 - p95_1
    pct_p95 = (p95_2 - p95_1) / p95_1 * 100
    
    ci_pct_str = "n/a"
    if k >= 10:
        boot_pct = []
        for _ in range(B):
            idx = np.random.choice(k, size=k, replace=True)
            b1 = v1_b[idx]
            b2 = v2_b[idx]
            bp95_1 = nearest_rank_p95(b1)
            bp95_2 = nearest_rank_p95(b2)
            boot_pct.append((bp95_2 - bp95_1) / bp95_1 * 100)
        ci_pct = np.percentile(boot_pct, [2.5, 97.5])
        ci_pct_str = f"[{ci_pct[0]:+.1f}%, {ci_pct[1]:+.1f}%]"

    gate = "PASS" if pct_p95 <= 10.0 else "FAIL"
    print(f"\n--- Bucket: {name} (n={k}) ---")
    print(f"v1: p50={p50_1} ms, p95={p95_1} ms")
    print(f"v2: p50={p50_2} ms, p95={p95_2} ms")
    print(f"Delta p50: {d_p50:+d} ms | Delta p95: {d_p95:+d} ms ({pct_p95:+.1f}%) | Gate: {gate}")
    print(f"Bootstrap 95% CI on p95 difference: {ci_pct_str}")

analyze_bucket("0 errors (clean)", bucket_0)
analyze_bucket("1 error", bucket_1)
analyze_bucket("2+ errors", bucket_multi)
