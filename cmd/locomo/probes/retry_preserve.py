"""Export the top 128 ranked turns and the exact excerpts already shown."""

from pathlib import Path
import json
import sys

root = Path(".locomo/retry")
if "--collect" in sys.argv:
    for ds, n in [("longmemeval", 20), ("locomo", 40)]:
        if ds == "longmemeval":
            data = {
                r["question_id"]: json.loads(r["evidence"])
                for r in map(
                    json.loads, (root / "preserve-00.jsonl").read_bytes().splitlines()
                )
            }
        else:
            data = {
                k: v
                for p in root.glob("preserve-conv-*.json")
                for k, v in json.loads(p.read_bytes()).items()
            }
        for i in range(1, n + 1):
            path = root / f"{ds}-{i}.json"
            packets = {}
            for x in json.loads(path.read_bytes()):
                pair = data.pop(x["id"])
                assert (
                    pair["Control"] == x["packet"]
                    and 0 < len(x["packet"].encode()) <= 8192
                )
                packets[x["id"]] = pair["Turns"]
            path.with_suffix(".turns").write_text(
                json.dumps(packets, ensure_ascii=False), encoding="utf8"
            )
        assert not data
        print(ds, "all controls verified")
    sys.exit()

focus = Path("focus.go")
runner = Path("cmd/locomo/longmem.go")
src = focus.read_text(encoding="utf8")
sig = "func packMessages(hits []candidate, query []string, remaining int) string {"
assert src.count(sig) == 1
src = src.replace(
    sig,
    sig
    + """
    return trackText(hits,query,remaining,nil)
}
func trackText(hits []candidate, query []string, remaining int, seen map[string]string) string {
""",
).replace(
    "messages = append(messages, m)",
    "messages = append(messages, m); if seen!=nil {seen[m.ID]=m.Text}",
)
src += """
type exportTurn struct{ID,At,Speaker,Text string; Seen bool}
type exportSet struct{Control string; Turns []exportTurn}
func(b *Bank) ExportRetry(ctx context.Context,q string)(exportSet,error){
    hits,err:=b.rank(ctx,q)
    if err!=nil{return exportSet{},err}
    seen:=map[string]string{}
    out:=exportSet{Control:trackText(hits,terms(q),8192,seen)}
    for i,h:=range hits{
        m:=h.message
        text,shown:=seen[m.ID]
        if !shown{
            if i>=128 {continue}
            text=m.Text
            if len(text)>512{text=h.excerpt()}
        }
        out.Turns=append(out.Turns,exportTurn{m.ID,m.At.Format("2006-01-02T15:04:05.000000000"),m.Speaker,text,shown})
    }
    return out,nil
}
func(b *Bank) Associations(ctx context.Context,id string,questions []string,_ [][]Message,_ [][]float32)error{
    pairs:=map[string]exportSet{}
    for i,q:=range questions{
        p,err:=b.ExportRetry(ctx,q)
        if err!=nil{return err}
        pairs[fmt.Sprintf("%s/%d",id,i)]=p
    }
    raw,err:=json.Marshal(pairs)
    if err!=nil{return err}
    return os.WriteFile(".locomo/retry/preserve-"+id+".json",raw,0600)
}
"""
src = src.replace('"math"', '"math"\n"os"')
s = runner.read_text(encoding="utf8")
s = (
    s[: s.index("start = time.Now()")]
    + """pair,err:=bank.ExportRetry(ctx,h.Question)
    if err!=nil{return result,err}
    buf,err:=json.Marshal(pair)
    result.Evidence=string(buf)
    return result,err"""
    + s[s.index("\n}\n\n// Adapt LongMemEval") :]
)
s = s.replace(".locomo/long-%02d.jsonl", ".locomo/retry/preserve-%02d.jsonl")
assert "preserve-%02d" in s
overlay = {}
for p, t in [(runner, s), (focus, src)]:
    target = root / ("preserve-" + p.name + ".txt")
    target.write_text(t, encoding="utf8")
    overlay[str(p.resolve())] = str(target.resolve())
(root / "preserve.json").write_text(json.dumps({"Replace": overlay}))
