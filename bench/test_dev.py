import unittest
from unittest.mock import patch

import beam_score
import check_dev
import coverage_dev
import dev
import fill
import xquad


class DevTests(unittest.TestCase):
    @patch("check_dev.check", return_value=False)
    def test_full_requires_pass(self, _):
        with self.assertRaises(SystemExit):
            dev.artifacts(True)

    @patch("check_dev.trace_hash", return_value="new")
    @patch("run.read", return_value={"trace": "old"})
    def test_stale_measurement(self, *_):
        with self.assertRaises(ValueError):
            check_dev.measurement(dev.ROOT, "result", "dev")

    def test_fixed_strata(self):
        pairs = [("a", str(i)) for i in range(12)] + [("b", "extra")]
        part = dev.sample(pairs, 7)
        self.assertIn("extra", part)
        self.assertEqual(part, dev.sample(reversed(pairs), 7))
        self.assertEqual(7, len(set(part)))

    def test_budget(self):
        self.assertEqual([["α", "β"], ["c"]], list(fill.batches(["α", "β", "c"], 4)))
        with self.assertRaises(ValueError):
            list(fill.batches([""]))

    def test_order(self):
        self.assertAlmostEqual(1, beam_score.tau(["x", "y"], ["x", "y"]))
        self.assertAlmostEqual(0, beam_score.tau(["x", "y"], ["y", "x"]))
        self.assertAlmostEqual(0, beam_score.tau(["x", "y"], []))
        self.assertLess(beam_score.tau(["x", "y", "z"], ["x", "z"]), 1)
        self.assertEqual(
            0,
            beam_score.score(
                "A\nB",
                ["first", "second"],
                True,
                [{"same": s} for s in [False, True, True, False]],
            ),
        )

    def test_judge_range(self):
        self.assertEqual(
            0.75,
            beam_score.score("x", ["a", "b"], False, [{"score": 1}, {"score": 0.5}]),
        )
        for score in [True, None, 0.7, -1]:
            with self.assertRaises(ValueError):
                beam_score.score("x", ["a"], False, [{"score": score}])

    def test_session_recall(self):
        labels = {"q": ("longmemeval", ["2", "3"])}
        traces = {"q": dict(Bytes=10, Packed=["2-1", "2-2"], Top=["3-3"])}
        result = coverage_dev.evaluate(labels, traces)
        self.assertEqual(0.5, result["longmemeval"]["recall"])
        traces["q"]["Bytes"] = 8193
        with self.assertRaises(ValueError):
            coverage_dev.evaluate(labels, traces)

    def test_exact_coverage(self):
        item = dict(ID="a", Correct=True)
        for rows in [[item, item], [item], [item, dict(ID="b", Correct=1)]]:
            with self.assertRaises(ValueError):
                check_dev.checked_rows(dict(rows=rows), ["a", "b"])

    @patch("builtins.print")
    def test_language_drop(self, _):
        labels = {f"{lang}/{i}": "0" for lang in xquad.LANGUAGES for i in range(120)}
        traces = {key: dict(Top=list(map(str, range(10)))) for key in labels}
        for i in range(12):
            labels[f"zh/{i}"] = "12"
        self.assertTrue(xquad.score(labels, traces))
        labels["zh/12"] = "12"
        self.assertFalse(xquad.score(labels, traces))
