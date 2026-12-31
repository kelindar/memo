import unittest
from unittest.mock import patch

import beam_score
import check_dev
import coverage_dev
import dev
import fill
import xquad
import readers


class DevTests(unittest.TestCase):
    def test_token_packing(self):
        from types import SimpleNamespace
        from pathlib import Path
        import runpy

        # Use a deterministic token counter without downloading a tokenizer.
        tokenizer = SimpleNamespace(count=len)
        with patch.dict("sys.modules", documents=tokenizer):
            trial = runpy.run_path(str(Path(__file__).with_name("token_trials.py")))
        records = {
            i: dict(at="2026-01-01", speaker="甲" if i < 10 else "乙", text="字" * 1100)
            for i in range(11)
        }
        trace = dict(Raw=list(records), Ranked=list(reversed(records)))
        for mode in ("tokens", "balance", "diversity", "combined"):
            packet = trial["pack"](records, trace, mode)
            self.assertLessEqual(len(packet), 8000)
            self.assertEqual("乙" in packet, mode != "tokens")
        self.assertFalse(trial["small_sources"](records))
        self.assertEqual(
            trial["fuse"]([[1, 2, 3], [4, 2], [5, 6]], True), [1, 4, 2, 5, 3, 6]
        )
        records[10]["text"] = "通知"
        small = trial["small_sources"](records)
        self.assertEqual(list(small), ["乙"])
        # A source may be described as complete only when every row fits.
        records[11] = dict(records[10], text="字" * 500)
        self.assertFalse(trial["small_sources"](records))
        rows = [
            dict(id=i, speaker=str(i % 2), at="2026-01-01", text=str(i))
            for i in range(6)
        ]
        tokenizer.history = lambda turns, _: "".join(t["Text"] for t in turns)
        tokenizer.documentation = lambda parts, _: ""
        groups = {0: rows[:3], 1: rows[3:]}
        self.assertEqual(trial["windows"]("", groups, [], [2, 1], "pairs"), "120")

    @patch("check_dev.check", return_value=False)
    def test_full_requires_pass(self, _):
        with self.assertRaises(SystemExit):
            dev.artifacts(True)

    @patch("check_dev.trace_hash", return_value="new")
    @patch("run.read", return_value={"trace": "old"})
    def test_stale_measurement(self, *_):
        with self.assertRaises(ValueError):
            check_dev.measurement(dev.ROOT, "result", "dev")

    def test_paired_readers(self):
        yes = dict(ID="a", Correct=True)
        no = dict(ID="b", Correct=False)
        old = dict(trace="frozen", rows=[yes, no])
        new = dict(
            trace="frozen", rows=[dict(no, Correct=True), dict(yes, Correct=False)]
        )
        self.assertEqual(
            readers.compare(old, new), dict(correct=1, n=2, gain=1, loss=1)
        )
        for change in (
            dict(trace="changed"),
            dict(rows=[yes]),
            dict(rows=[yes, yes]),
            dict(rows=[yes, dict(no, Correct=0)]),
        ):
            with self.assertRaises(ValueError):
                readers.compare(old, dict(new, **change))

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
