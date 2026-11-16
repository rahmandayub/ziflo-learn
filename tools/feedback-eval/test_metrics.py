#!/usr/bin/env python3
"""Tests for the metric layer. No model calls, no network, no quota.

Run with `make eval-test` (or `python3 -m unittest discover -s tools/feedback-eval`).

These pin the two things that went wrong in the first audit pass:
  1. a turn with no tool call was scored as a detection miss;
  2. two scripts computed the same rate slightly differently.
"""
import unittest

import metrics


def gold_item(id_, has_error, spans=(), should_suggest=False, category="verb_form",
              uncertain=False, acceptable=(), level=None):
    item = {
        "id": id_,
        "gold": {
            "has_error": has_error,
            "errors": [{"span": s, "category": category, "correction": "x"} for s in spans],
            "should_suggest": should_suggest,
        },
    }
    if uncertain:
        item["gold"]["uncertain"] = True
    if acceptable:
        item["acceptable"] = [
            {"span": s, "category": category, "correction": "x"} for s in acceptable
        ]
    if level:
        item["level"] = level
    return item


def result(id_, payload=True, spans=(), latency=1000, **extra):
    r = {
        "id": id_,
        "payload": '{"status":"correct"}' if payload else "",
        "reported_spans": list(spans),
        "latency_ms": latency,
    }
    r.update(extra)
    return r


class OverlapTests(unittest.TestCase):
    def test_exact_and_narrowed_span_match(self):
        self.assertTrue(metrics.overlaps("go", "go"))
        self.assertTrue(metrics.overlaps("that you come", "you come"))
        self.assertTrue(metrics.overlaps("don't has", "don't has"))

    def test_empty_never_matches(self):
        self.assertFalse(metrics.overlaps("", "go"))
        self.assertFalse(metrics.overlaps("go", ""))

    def test_unrelated_words_do_not_match(self):
        self.assertFalse(metrics.overlaps("went", "go"))


class ReliabilityTests(unittest.TestCase):
    def test_no_tool_call_is_not_a_detection_miss(self):
        """The bug from the first pass: an empty payload must not lower recall."""
        gold = {"A1": gold_item("A1", True, ["go"])}
        rows = [result("A1", payload=False)]
        m = metrics.analyse(rows, gold)

        self.assertEqual(m["tool_fire"]["no_call"], 1)
        self.assertEqual(m["tool_fire"]["fired"], 0)
        # Conditional recall has no denominator left, so it is 0/0 -> 0 and
        # must NOT be reported as a 0% recall failure against the model.
        self.assertEqual(m["detection"]["error_items"], 0)
        # Overall recall still counts it: the learner received nothing.
        self.assertEqual(m["detection"]["overall_recall_pct"], 0.0)
        self.assertEqual(m["tool_fire"]["no_call_ids"], ["A1"])

    def test_no_call_turn_is_excluded_from_precision_denominator(self):
        gold = {"A1": gold_item("A1", True, ["go"]), "A2": gold_item("A2", True, ["go"])}
        rows = [
            result("A1", payload=True, spans=["go->went"]),
            result("A2", payload=False),
        ]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["detection"]["reported_spans"], 1)
        self.assertEqual(m["detection"]["precision_pct"], 100.0)
        self.assertEqual(m["detection"]["recall_pct"], 100.0)
        self.assertEqual(m["detection"]["overall_recall_pct"], 50.0)

    def test_tool_fire_rate_matches_standalone_helper(self):
        rows = [result("A1"), result("A2", payload=False), result("A3")]
        self.assertEqual(metrics.tool_fire(rows)["rate_pct"], 66.7)
        m = metrics.analyse(rows, {r["id"]: gold_item(r["id"], False) for r in rows})
        self.assertEqual(m["tool_fire"]["rate_pct"], metrics.tool_fire(rows)["rate_pct"])


class FalsePositiveTests(unittest.TestCase):
    def test_denominator_is_all_clean_items_not_only_scored(self):
        gold = {"P1": gold_item("P1", False), "P2": gold_item("P2", False)}
        rows = [result("P1", spans=["go->went"]), result("P2", payload=False)]
        m = metrics.analyse(rows, gold)
        # 1 of 2 clean items flagged, not 1 of 1.
        self.assertEqual(m["false_positives"]["clean_items"], 2)
        self.assertEqual(m["false_positives"]["clean_items_scored"], 1)
        self.assertEqual(m["false_positives"]["rate_pct"], 50.0)

    def test_clean_turn_with_no_call_is_not_a_false_positive(self):
        gold = {"P1": gold_item("P1", False)}
        m = metrics.analyse([result("P1", payload=False)], gold)
        self.assertEqual(m["false_positives"]["items"], 0)


class RegisterTests(unittest.TestCase):
    def test_mismatch_without_alternative_is_counted(self):
        gold = {"U1": gold_item("U1", False)}
        rows = [result("U1", register_match=False, alternatives=[])]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["enhancement"]["register_mismatch"], 1)
        self.assertEqual(m["enhancement"]["register_mismatch_without_alternative"], 1)
        self.assertEqual(m["enhancement"]["coverage_pct"], 0.0)

    def test_mismatch_with_alternative_is_covered(self):
        gold = {"U1": gold_item("U1", False)}
        rows = [result("U1", register_match=False, alternatives=[{"text": "Could I see the menu?"}])]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["enhancement"]["register_mismatch_ok"], 1)
        self.assertEqual(m["enhancement"]["coverage_pct"], 100.0)

    def test_v1_payload_does_not_claim_register_coverage(self):
        gold = {"U1": gold_item("U1", False)}
        m = metrics.analyse([result("U1")], gold)
        self.assertEqual(m["enhancement"]["register_mismatch"], 0)
        self.assertEqual(m["enhancement"]["coverage_pct"], 0.0)


class LatencyTests(unittest.TestCase):
    def test_percentiles_ignore_no_call_turns(self):
        gold = {f"A{i}": gold_item(f"A{i}", False) for i in range(4)}
        rows = [
            result("A0", payload=False, latency=0),
            result("A1", latency=100),
            result("A2", latency=200),
            result("A3", latency=300),
        ]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["latency_ms"]["n"], 3)
        self.assertEqual(m["latency_ms"]["median"], 200)
        self.assertEqual(m["latency_ms"]["p95"], 300)


class SuggestionTests(unittest.TestCase):
    def test_coverage_counts_only_items_that_need_one(self):
        gold = {
            "G1": gold_item("G1", True, ["go"], should_suggest=True),
            "G2": gold_item("G2", True, ["go"], should_suggest=False),
        }
        rows = [result("G1", spans=["go->went"], suggestion=True), result("G2", spans=["go->went"])]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["suggestions"]["needed"], 1)
        self.assertEqual(m["suggestions"]["coverage_pct"], 100.0)

    def test_alternative_coverage_and_false_trigger(self):
        gold = {
            "E1": {"id": "E1", "gold": {"has_error": False, "errors": []}, "register": ["Could you..."]},
            "E2": {"id": "E2", "gold": {"has_error": False, "errors": []}, "register": ["Please..."]},
            "C1": {"id": "C1", "gold": {"has_error": False, "errors": []}, "register": []},
            "C2": {"id": "C2", "gold": {"has_error": False, "errors": []}, "register": []},
        }
        rows = [
            result("E1", alternatives=[{"text": "Could you please..."}]),
            result("E2", alternatives=[]),
            result("C1", alternatives=[{"text": "Unnecessary alt"}]), # false trigger
            result("C2", alternatives=[]),
        ]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["enhancement"]["alternative_expected"], 2)
        self.assertEqual(m["enhancement"]["alternative_covered"], 1)
        self.assertEqual(m["enhancement"]["alternative_coverage_pct"], 50.0)
        self.assertEqual(m["enhancement"]["alternative_not_expected"], 2)
        self.assertEqual(m["enhancement"]["alternative_false_trigger"], 1)
        self.assertEqual(m["enhancement"]["alternative_false_trigger_pct"], 50.0)


class AdjudicatedSpanTests(unittest.TestCase):
    """A label the corpus adjudicates as acceptable is a TP, not a FP."""

    def test_acceptable_span_on_clean_item_is_not_a_false_positive(self):
        # H512: "Neither ... was" -- flagging "was" is defensible.
        gold = {"H512": gold_item("H512", False, acceptable=["was"], uncertain=True)}
        rows = [result("H512", spans=["was->were"])]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["false_positives"]["items"], 0)
        self.assertEqual(m["detection"]["valid_spans"], 1)
        self.assertEqual(m["detection"]["adjudicated_spans"], 1)
        self.assertEqual(m["detection"]["precision_pct"], 100.0)

    def test_unadjudicated_span_on_clean_item_still_counts(self):
        gold = {"P1": gold_item("P1", False, acceptable=["was"])}
        rows = [result("P1", spans=["was->were", "menu->the menu"])]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["false_positives"]["items"], 1)
        self.assertEqual(m["detection"]["valid_spans"], 1)
        self.assertEqual(m["detection"]["reported_spans"], 2)

    def test_second_valid_answer_counts_as_detection(self):
        # H204: "suggest that you take" and "suggest you take" are both right.
        gold = {"H204": gold_item("H204", True, ["suggest you to take"],
                                  acceptable=["suggest you take"], uncertain=True)}
        rows = [result("H204", spans=["suggest you take->suggest you take"])]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["detection"]["detected"], 1)
        self.assertEqual(m["detection"]["valid_spans"], 1)

    def test_certain_only_recall_excludes_uncertain_labels(self):
        gold = {
            "A1": gold_item("A1", True, ["go"]),
            "A2": gold_item("A2", True, ["was"], uncertain=True),
        }
        rows = [result("A1", spans=["go->went"]), result("A2")]
        m = metrics.analyse(rows, gold)
        self.assertEqual(m["detection"]["overall_recall_pct"], 50.0)
        self.assertEqual(m["detection"]["certain_overall_recall_pct"], 100.0)
        self.assertEqual(m["detection"]["certain_gold_error_items"], 1)


class TranslationCoverageTests(unittest.TestCase):
    def test_beginner_alternatives_need_translation_ids(self):
        gold = {"B1": gold_item("B1", False, level="Beginner"),
                "I1": gold_item("I1", False, level="Intermediate"),
                "A1": gold_item("A1", False, level="Advanced")}
        rows = [
            result("B1", alternatives=[{"text": "one", "translation_id": "satu"}]),
            result("I1", alternatives=[{"text": "one", "translation_id": ""},
                                       {"text": "two"}], level="Intermediate"),
            result("A1", alternatives=[{"text": "one", "translation_id": ""}], level="Advanced"),
        ]
        m = metrics.analyse(rows, gold)
        t = m["enhancement"]
        self.assertEqual(t["translation_turns"], 2)
        self.assertEqual(t["translation_covered"], 1)
        self.assertEqual(t["translation_coverage_pct"], 50.0)
        self.assertEqual(t["translation_missing_alternatives"], 2)


class BaselineFileTests(unittest.TestCase):
    def test_committed_baseline_parses_and_has_required_keys(self):
        """The committed baseline is the regression reference; a broken file
        silently turns every comparison into a no-op."""
        import json
        import os

        path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "baseline-v1.json")
        with open(path, encoding="utf-8") as f:
            b = json.load(f)
        for key in ("tool_fire", "detection", "false_positives", "suggestions",
                    "enhancement", "reliability", "latency_ms"):
            self.assertIn(key, b)
        self.assertGreater(b["items"], 0)
        # A no-call turn must be visible in the baseline itself.
        self.assertGreater(b["tool_fire"]["no_call"], 0)
        # v1 has no register field, so this must be zero rather than a pass.
        self.assertEqual(b["enhancement"]["register_mismatch"], 0)


class ProvenanceTests(unittest.TestCase):
    """A run's commit comes from its own summary, never the current checkout."""

    def test_reads_commit_from_sibling_summary(self):
        import os
        import tempfile

        import eval_report

        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, "summary.md"), "w", encoding="utf-8") as f:
                f.write("Run: 2026-11-03T16:08:49+07:00 · profile: v2 · commit: 7ac39c1ebc36abc\n")
            self.assertEqual(eval_report.run_commit(os.path.join(d, "results.jsonl")), "7ac39c1ebc36")

    def test_old_run_without_commit_line_is_unrecorded(self):
        import os
        import tempfile

        import eval_report

        with tempfile.TemporaryDirectory() as d:
            with open(os.path.join(d, "summary.md"), "w", encoding="utf-8") as f:
                f.write("Run: 2026-11-03T12:03:10+07:00 · profile: v2 · items: 117\n")
            self.assertIsNone(eval_report.run_commit(os.path.join(d, "results.jsonl")))

    def test_missing_summary_is_unrecorded(self):
        import os
        import tempfile

        import eval_report

        with tempfile.TemporaryDirectory() as d:
            self.assertIsNone(eval_report.run_commit(os.path.join(d, "results.jsonl")))


if __name__ == "__main__":
    unittest.main()


class GateTests(unittest.TestCase):
    def test_committed_v2_snapshot_passes_enforced_thresholds(self):
        import contextlib
        import io
        import os

        import gate

        path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "baseline-v2.json")
        with contextlib.redirect_stdout(io.StringIO()):
            failures = gate.validate_snapshot(path)
        self.assertEqual(failures, [])

    def test_gate_fails_when_enforced_threshold_is_missed(self):
        import contextlib
        import io
        import json
        import os
        import tempfile

        import gate

        bad = {
            "_meta": {},
            "metrics": {
                "uncertain_certain_recall_overall": 90.0,
                "precision": 80.0,
                "fp_rate": 5.0,
                "alt_coverage": 100.0,
                "translation_coverage": 100.0,
                "tool_fire_pct": 99.9,
            },
            "thresholds": {
                "uncertain_certain_recall_overall": {"kind": "min", "value": 98.0, "enforced": True},
                "precision": {"kind": "min", "value": 98.0, "enforced": True},
                "fp_rate": {"kind": "max", "value": 2.0, "enforced": True},
            },
        }
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "baseline.json")
            with open(path, "w", encoding="utf-8") as f:
                json.dump(bad, f)
            with contextlib.redirect_stdout(io.StringIO()):
                failures = gate.validate_snapshot(path)
        self.assertEqual(len(failures), 3)

    def test_fresh_run_gate_uses_reliability_run_for_detection_metrics(self):
        import contextlib
        import io
        import json
        import os
        import tempfile

        import gate

        baseline = {
            "metrics": {"tool_fire_pct": 100.0, "alt_coverage": 80.0},
            "thresholds": {
                "tool_fire_pct": {"kind": "min", "value": 99.5, "enforced": True},
                "alt_coverage": {"kind": "min", "value": 80.0, "enforced": True},
            },
            "tolerance": {},
        }
        with tempfile.TemporaryDirectory() as d:
            corpus = os.path.join(d, "corpus.jsonl")
            with open(corpus, "w", encoding="utf-8") as f:
                f.write(json.dumps({"id": "A1", "gold": {"has_error": False, "errors": []},
                                    "register": ["polite"]}) + "\n")
            policy = os.path.join(d, "policy.jsonl")
            with open(policy, "w", encoding="utf-8") as f:
                f.write(json.dumps({"id": "A1", "payload": '{"status":"not_applicable"}',
                                    "tool_called": True, "latency_ms": 100,
                                    "alternatives": [{"register": "polite", "text": "x"}]}) + "\n")
            rel = os.path.join(d, "rel.jsonl")
            with open(rel, "w", encoding="utf-8") as f:
                f.write(json.dumps({"id": "A1", "payload": '{"status":"not_applicable"}',
                                    "tool_called": True, "latency_ms": 100,
                                    "alternatives": []}) + "\n")
            with contextlib.redirect_stdout(io.StringIO()):
                failures = gate.validate_run(baseline, corpus, policy, reliability_results=rel)
        # The production run did not pass L2, so alt coverage there is 0; the
        # gate must take it from the policy run, not fail on the split.
        self.assertEqual(failures, [])
