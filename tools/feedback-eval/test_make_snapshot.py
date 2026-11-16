#!/usr/bin/env python3
"""Tests for the committed-snapshot generator. No model calls, no quota.

The snapshot mixes two kinds of measurement:
  - detection/reliability metrics from the production-path run (retry + L2
    admission on, trigger-driven L2);
  - L2 coverage metrics from the canonical policy run, which forces L2 for
    every item.
A single run cannot supply both: the policy run bypasses retries and admission,
and the production run does not force L2 for every item. These tests pin the
overlay split so neither number can silently come from the wrong run.
"""
import json
import os
import tempfile
import unittest

import make_snapshot


def write_jsonl(path, rows):
    with open(path, "w", encoding="utf-8") as f:
        for row in rows:
            f.write(json.dumps(row) + "\n")


def write_summary(path, commit):
    with open(path, "w", encoding="utf-8") as f:
        f.write(f"Run: 2026-11-16T00:00:00Z · model: models/gemini-3.8-live · commit: {commit}\n")


class SnapshotOverlayTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = self.tmp.name
        self.corpus = os.path.join(self.dir, "corpus.jsonl")
        write_jsonl(self.corpus, [
            {"id": "E1", "gold": {"has_error": True, "errors": [{"span": "go"}]}},
            {"id": "E2", "gold": {"has_error": True, "errors": [{"span": "came"}]}},
            {"id": "C1", "gold": {"has_error": False, "errors": []}, "register": ["polite"],
             "level": "intermediate"},
            {"id": "C2", "gold": {"has_error": False, "errors": []}},
        ])

        # Canonical policy run: L2 forced for every item, so the clean item has
        # an alternative (alt_coverage 100%); one error turn is not fired, so
        # tool-fire and certain-only recall are lower than the production run.
        self.canonical = os.path.join(self.dir, "canonical.jsonl")
        write_jsonl(self.canonical, [
            {"id": "E1", "payload": '{"status":"corrected"}', "reported_spans": ["go"],
             "tool_called": True, "latency_ms": 1000},
            {"id": "E2", "payload": "", "reported_spans": [], "tool_called": False,
             "latency_ms": 0},
            {"id": "C1", "payload": '{"status":"not_applicable"}', "reported_spans": [],
             "tool_called": True, "latency_ms": 900,
             "alternatives": [{"register": "polite", "text": "Could you help me?",
                               "translation_id": "Bisakah Anda membantu saya?"}]},
            {"id": "C2", "payload": "", "reported_spans": [], "tool_called": False,
             "latency_ms": 0},
        ])
        write_summary(os.path.join(self.dir, "summary.md"), "1111111aaaaa")

        # Production-path run: fires every turn and detects both errors, but the
        # clean control yields a false positive and no L2 pass, so precision,
        # fp_rate and alt_coverage all differ from the canonical run.
        self.reliability = os.path.join(self.dir, "reliability", "results.jsonl")
        os.makedirs(os.path.dirname(self.reliability))
        write_jsonl(self.reliability, [
            {"id": "E1", "payload": '{"status":"corrected"}', "reported_spans": ["go"],
             "tool_called": True, "latency_ms": 1200, "retry_count": 1},
            {"id": "E2", "payload": '{"status":"corrected"}', "reported_spans": ["came"],
             "tool_called": True, "latency_ms": 1100},
            {"id": "C1", "payload": '{"status":"corrected"}', "reported_spans": ["zzz"],
             "tool_called": True, "latency_ms": 900},
            {"id": "C2", "payload": '{"status":"not_applicable"}', "reported_spans": [],
             "tool_called": True, "latency_ms": 800},
        ])
        write_summary(os.path.join(os.path.dirname(self.reliability), "summary.md"), "2222222bbbbb")

    def tearDown(self):
        self.tmp.cleanup()

    def test_tool_fire_comes_from_production_path_run(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus,
                                            reliability_results=self.reliability)
        # Canonical run fired 2/4 = 50%; production run fired 4/4 = 100%.
        self.assertEqual(snap["metrics"]["tool_fire_pct"], 100.0)

    def test_recall_comes_from_production_path_run(self):
        # Canonical misses E2 (not fired); production detects both errors, so
        # certain-only recall is 100% there but 50% in the canonical run.
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus,
                                            reliability_results=self.reliability)
        self.assertEqual(snap["metrics"]["uncertain_certain_recall_overall"], 100.0)
        canonical_only = make_snapshot.build_snapshot(self.canonical, self.corpus)
        self.assertEqual(canonical_only["metrics"]["uncertain_certain_recall_overall"], 50.0)

    def test_detection_metrics_come_from_production_path_run(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus,
                                           reliability_results=self.reliability)
        # The production run has one valid span of two and one false-positive
        # control; the canonical run has neither. Retry changes detection too.
        self.assertAlmostEqual(snap["metrics"]["precision"], 66.67, places=2)
        self.assertEqual(snap["metrics"]["fp_rate"], 50.0)
        self.assertEqual(snap["_meta"]["generated_from"], self.canonical)

    def test_l2_metrics_stay_from_canonical_run(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus,
                                           reliability_results=self.reliability)
        # Only the policy run forces L2 for every register-expected item.
        self.assertEqual(snap["metrics"]["alt_coverage"], 100.0)
        self.assertEqual(snap["metrics"]["translation_coverage"], 100.0)

    def test_meta_records_both_run_provenances(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus,
                                            reliability_results=self.reliability)
        self.assertEqual(snap["_meta"]["run_commit"], "1111111aaaaa")
        self.assertEqual(snap["_meta"]["reliability_from"], self.reliability)
        self.assertEqual(snap["_meta"]["reliability_run_commit"], "2222222bbbbb")

    def test_meta_maps_each_metric_to_its_run(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus,
                                            reliability_results=self.reliability)
        src = snap["_meta"]["metric_sources"]
        for key in ("tool_fire_pct", "uncertain_certain_recall_overall",
                    "precision", "fp_rate"):
            self.assertEqual(src[key], "reliability_from", key)
        for key in ("alt_coverage", "translation_coverage"):
            self.assertEqual(src[key], "generated_from", key)

    def test_without_overlay_all_metrics_map_to_canonical(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus)
        src = snap["_meta"]["metric_sources"]
        self.assertEqual(set(src.values()), {"generated_from"})

    def test_without_overlay_tool_fire_stays_canonical(self):
        snap = make_snapshot.build_snapshot(self.canonical, self.corpus)
        self.assertEqual(snap["metrics"]["tool_fire_pct"], 50.0)
        self.assertNotIn("reliability_from", snap["_meta"])


if __name__ == "__main__":
    unittest.main()
