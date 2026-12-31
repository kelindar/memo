from decimal import Decimal
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase, mock

import compare
import precision
import run
import smoke
import support


class HarnessTests(TestCase):
    def test_smoke(self):
        pairs = [("a", "1"), ("a", "2"), ("b", "3")]
        ids = smoke.strata(pairs, lambda _: 1)
        self.assertEqual(ids, smoke.strata(reversed(pairs), lambda _: 1))
        self.assertEqual(len(ids), 2)
        self.assertIn("3", ids)
        with self.assertRaises(ValueError):
            smoke.compare({"one": True}, {"two": True})
        same = smoke.compare({"a": 0.5}, {"a": 0.5})
        better = smoke.compare({"a": 0.5}, {"a": 1})
        worse = smoke.compare({"a": 0.5}, {"a": 0.25})
        self.assertFalse(smoke.gate({"beam1M": same}))
        self.assertTrue(smoke.gate({"beam1M": better}))
        with self.assertRaises(SystemExit):
            smoke.gate({"beam1M": better, "beam10M": worse})

    def test_smoke_default(self):
        with mock.patch("sys.argv", ["run.py"]), mock.patch.object(
            smoke, "main"
        ) as sample:
            run.main()
            sample.assert_called_once_with(Decimal(0))

    def test_unchanged_suite(self):
        with mock.patch(
            "sys.argv", ["run.py", "all", "--budget", ".05"]
        ), mock.patch.object(smoke, "main", return_value=False), mock.patch(
            "subprocess.run"
        ), mock.patch.object(
            run, "run_precision", return_value={}
        ), mock.patch.object(
            run, "run_support"
        ), mock.patch.object(
            run, "run_live"
        ) as live, mock.patch.object(
            run, "check_suite"
        ):
            run.main()
            self.assertEqual(live.call_args.args[1].budget, 0)

    def test_match(self):
        for a, b in [
            ("eror", "error"),
            ("Reedis", "Redis"),
            ("typscript", "typescript"),
            ("typsecript", "typescript"),
        ]:
            self.assertTrue(precision.near(a, b))
        self.assertFalse(precision.near("k9s", "k8s"))
        self.assertFalse(precision.near("word", "ward"))
        self.assertTrue(
            precision.named(
                "¿Dónde está Álex?", dict(canonical_name="test", aliases=["Álex"])
            )
        )

    def test_assertions(self):
        exp = {"relevantBeliefs": {"shouldOnlyInclude": [], "mustInclude": ["p"]}}
        self.assertEqual([], precision.errors(exp, ["p"], [], [], ""))
        self.assertTrue(precision.errors(exp, ["p"], [], ["unexpected"], ""))
        self.assertTrue(
            precision.errors(
                {"noiseCheck": {"mustNotSurface": ["p"]}}, ["p"], [], [], ""
            )
        )

    def test_compare(self):
        def report(rows):
            return {
                "summary": {"dataset": "locomo"},
                "rows": [{"id": i, "category": k, "correct": ok} for i, k, ok in rows],
            }

        left = report([(1, "1", True), (2, "5", False)])
        right = report([(2, "5", True), (1, "1", False)])
        with mock.patch.dict(compare.SIZES, locomo=(2, 1)):
            groups = compare.compare(left, right)
            self.assertEqual(groups["all"]["gain"], 1)
            self.assertEqual(groups["standard"]["loss"], 1)
            self.assertEqual(groups["standard"]["gain"], 0)
            right["rows"].pop()
            with self.assertRaises(ValueError):
                compare.compare(left, right)

    def test_budget(self):
        def fake(cmd, **kw):
            self.assertEqual(Decimal(cmd[cmd.index("-budget") + 1]), Decimal("0.004"))
            kw["stdout"].write(
                b"embedding-8b batches=0\nluna calls=1\nAccounted $0.00010\n"
            )
            return mock.Mock(returncode=0)

        with TemporaryDirectory() as tmp, mock.patch.object(
            run, "ROOT", Path(tmp)
        ), mock.patch.object(run.subprocess, "run", fake):
            logs = Path(tmp) / "logs"
            logs.mkdir()
            (logs / "trial.0.log").write_text("Accounted $0.091")
            self.assertEqual(run.invoke("trial", Decimal(".095"), [])["luna"], 1)
            (logs / "trial.2.log").write_text("interrupted")
            with self.assertRaises(ValueError):
                run.invoke("trial", Decimal(".095"), [])

    def test_suite(self):
        def result(ds, trial, n, correct):
            return dict(
                dataset=ds, trial=trial, groups={"all": dict(n=n, correct=correct)}
            )

        reports = {
            "precision-plain": result("precision", "plain", 89, 63),
            "supportbench": result("supportbench", "live", 114, 92),
            "longmemeval": result("longmemeval", "live", 500, 450),
            "locomo": result("locomo", "live", 1986, 1609),
        }
        reports["locomo"]["groups"]["standard"] = dict(n=1540, correct=1232)
        reports["precision-plain"]["retrieval"] = dict(
            active=43, active_passes=26, precision=0.7, nonempty_sessions=9, drift=0.15
        )
        with mock.patch.object(run, "save") as save, mock.patch("builtins.print"):
            run.check_suite(reports)
            self.assertEqual(5, len(save.call_args.args[1]["checks"]))
            reports["supportbench"]["groups"]["all"]["correct"] = 91
            with self.assertRaises(SystemExit):
                run.check_suite(reports)
            reports["supportbench"]["groups"]["all"]["correct"] = 92
            reports["precision-plain"]["groups"]["all"]["correct"] = 62
            with self.assertRaises(SystemExit):
                run.check_suite(reports)
            reports["precision-plain"] = result("precision", "fuzzy", 89, 89)
            with self.assertRaises(ValueError):
                run.check_suite(reports)
            reports["precision-plain"] = result("precision", "lookup", 77, 77)
            with self.assertRaises(ValueError):
                run.check_suite(reports)

    def test_plain(self):
        belief = dict(
            _id="x",
            user_id=precision.USER,
            scope=["s"],
            pinned=False,
            type="entity",
            content="original",
        )
        case = dict(caseId="i", query="query", scope=["s"])
        with mock.patch.object(
            precision,
            "cases",
            return_value=[(dict(case, caseId=str(i)), [belief]) for i in range(89)],
        ), TemporaryDirectory() as tmp, mock.patch.object(precision, "ROOT", Path(tmp)):
            precision.prepare(plain=True)
            row = run.read(Path(tmp) / "plain.json")[0]
            self.assertNotIn("Names", row)
            self.assertEqual(
                row["Records"], [dict(ID="x", Speaker="record", Text="original")]
            )

    def test_support(self):
        q = dict(id="1", category="conflict")
        result = dict(
            ID="1", Answer="reply", Correct=True, Reason="TRAP: wrong", Bytes=8192
        )
        self.assertFalse(support.score([q], [result])[0]["correct"])
        for invalid in [dict(Bytes=8193), dict(ID="2"), dict(Correct=None)]:
            with self.assertRaises(ValueError):
                support.score([q], [result | invalid])

    def test_retrieval_gate(self):
        metrics = dict(
            active=43, active_passes=26, precision=0.70, nonempty_sessions=9, drift=0.15
        )
        self.assertTrue(precision.passes(metrics))
        for bad in [
            dict(active_passes=25),
            dict(precision=0.69),
            dict(nonempty_sessions=0, drift=None),
            dict(drift=0.16),
        ]:
            self.assertFalse(precision.passes(metrics | bad))
