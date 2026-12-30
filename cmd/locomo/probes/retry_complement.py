"""Export complementary packets through the production ranker and packer, offline."""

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
                    json.loads, (root / "complement-00.jsonl").read_bytes().splitlines()
                )
            }
        else:
            data = {
                k: v
                for p in root.glob("complement-conv-*.json")
                for k, v in json.loads(p.read_bytes()).items()
            }
        changed = 0
        for i in range(1, n + 1):
            path = root / f"{ds}-{i}.json"
            packets = {}
            for x in json.loads(path.read_bytes()):
                control, alternate = data.pop(x["id"])
                assert control == x["packet"] and 0 < len(alternate.encode()) <= 8192
                packets[x["id"]] = alternate
                changed += control != alternate
            path.with_suffix(".complement").write_text(json.dumps(packets))
        assert not data
        print(ds, changed)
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
    return trackSelection(hits,query,remaining,nil)
}
func trackSelection(hits []candidate, query []string, remaining int, seen map[string]bool) string {
""",
).replace(
    "messages = append(messages, m)",
    "messages = append(messages, m); if seen!=nil {seen[m.ID]=true}",
)
src += """
func(b *Bank) Complement(ctx context.Context,q string)([2]string,error){
    hits,err:=b.rank(ctx,q)
    if err!=nil{return [2]string{},err}
    seen:=map[string]bool{}
    words:=terms(q)
    first:=trackSelection(hits,words,8192,seen)
    tail:=hits[min(3,len(hits)):]
    slices.SortStableFunc(tail,func(a,b candidate)int{
        if seen[a.message.ID]==seen[b.message.ID]{return 0}
        if seen[a.message.ID]{return 1}
        return -1
    })
    return [2]string{first,packMessages(hits,words,8192)},nil
}
func(b *Bank) Associations(ctx context.Context,id string,questions []string,_ [][]Message,_ [][]float32)error{
    pairs:=map[string][2]string{}
    for i,q:=range questions{
        p,err:=b.Complement(ctx,q)
        if err!=nil{return err}
        pairs[fmt.Sprintf("%s/%d",id,i)]=p
    }
    raw,err:=json.Marshal(pairs)
    if err!=nil{return err}
    return os.WriteFile(".locomo/retry/complement-"+id+".json",raw,0600)
}
"""
src = src.replace('"math"', '"math"\n"os"')
s = runner.read_text(encoding="utf8")
s = (
    s[: s.index("start = time.Now()")]
    + """pair,err:=bank.Complement(ctx,h.Question)
    if err!=nil{return result,err}
    buf,err:=json.Marshal(pair)
    result.Evidence=string(buf)
    return result,err"""
    + s[s.index("\n}\n\n// Adapt LongMemEval") :]
)
s = s.replace(".locomo/long-%02d.jsonl", ".locomo/retry/complement-%02d.jsonl")
assert "complement-%02d" in s
overlay = {}
for p, t in [(runner, s), (focus, src)]:
    target = root / ("complement-" + p.name + ".txt")
    target.write_text(t, encoding="utf8")
    overlay[str(p.resolve())] = str(target.resolve())
(root / "complement.json").write_text(json.dumps({"Replace": overlay}))
