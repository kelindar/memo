"""Score frozen packets through Bank.Answer and the original LongMemEval judge."""

import json
import sys
from pathlib import Path

variant = sys.argv[1] if len(sys.argv) > 1 else "top3"
assert variant in ("top3", "length", "average", "volume", "shift", "inference", "joint")
root = Path(".locomo/assoc")
runner = Path("cmd/locomo/longmem.go")
s = runner.read_text(encoding="utf8")
s = (
    s.replace("type longHistory struct {", "type longHistory struct {\nPacket string")
    .replace(".locomo/lme.json", f".locomo/assoc/{variant}-input.json")
    .replace(".locomo/long-%02d.jsonl", f".locomo/assoc/scored-{variant}-%02d.jsonl")
)
s = s.replace(
    "groups, needed := longGroups(histories, batch)",
    "var groups [][]string\nvar needed map[int]bool",
)
s = s.replace(
    "bank.Answer(ctx, h.Question, 8192)",
    "bank.Answer(context.WithValue(ctx, memo.FrozenKey{}, h.Packet), h.Question, 8192)",
)
focus = Path("focus.go")
if variant in ("inference", "joint"):
    extra = """For personal history, prioritize what the user reported over suggestions or examples. In your notes, match each relevant event to its own date and speaker. Separate new events from repeated mentions, plans and corrections. For totals and comparisons, list distinct items and their values, then do the arithmetic. Anchor relative dates to the record date, and elapsed time to the question date. For current state, use the latest supported update.
When the evidence clearly identifies the intended event or item, answer the requested detail even if an incidental qualifier is approximate. Give a supported estimate or inference with a brief qualification when appropriate. Never invent a missing value or accept a false premise. Abstain when the requested fact itself cannot be supported.
"""
    assert s.count("r.generate(ctx, trialPrompt+text+") == 1
    s = s.replace(
        "r.generate(ctx, trialPrompt+text+",
        "r.generate(ctx, trialPrompt+`" + extra + "`+text+",
    )
f = focus.read_text(encoding="utf8")
a = f.index("records, err := b.Context(ctx, question, maxBytes)")
f = (
    f[:a]
    + "records := ctx.Value(FrozenKey{}).(string)\n"
    + f[f.index("out, err :=", a) :]
    + "\ntype FrozenKey struct{}\n"
)
assert f"scored-{variant}-%02d" in s and "memo.FrozenKey" in s
overlay = {}
for p, t in [(runner, s), (focus, f)]:
    target = root / (variant + "-" + p.name + ".txt")
    target.write_text(t, encoding="utf8")
    overlay[str(p.resolve())] = str(target.resolve())
(root / f"{variant}-overlay.json").write_text(json.dumps({"Replace": overlay}))
