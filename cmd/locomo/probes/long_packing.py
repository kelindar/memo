"""Build an isolated LongMemEval packing replay with Go's -overlay."""

import json
import sys
from pathlib import Path

root = Path(".locomo/assoc")
focus = Path("focus.go")
runner = Path("cmd/locomo/longmem.go")
src = focus.read_text(encoding="utf8")
pack = src[src.index("func packMessages") : src.index("func terms")]
pack = pack.replace("packMessages(", "packLong(").replace(
    "remaining int) string",
    "remaining int, variant string) (string, []Message)",
)
pack = (
    pack.replace(
        "share := remaining / 16",
        """share := remaining / 16
        sizes, counts := map[string]int{}, map[string]int{}
        for _, h := range hits[:min(len(hits),16)] {
            sizes[h.message.Speaker] += len(h.message.Text)
            counts[h.message.Speaker]++
        }
        protect := map[string]int{"compact":0,"both":0,"top1":1,"top3":3,"top5":5,"top8":8}
        fallback := variant=="both" || variant=="fallback" """,
    )
    .replace(
        "if !full || i >= 3 && len(m.Text) > share {",
        """if n,ok:=protect[variant]; ok && i>=n && m.Speaker=="assistant" {full=false}
        if i>=3 {
            switch variant {
            case "length": full = full && len(m.Text)<=share
            case "volume": full = full && sizes[m.Speaker]<=8*share
            case "average": full = full && sizes[m.Speaker]<=counts[m.Speaker]*share
            }
        }
        if !full {""",
    )
    .replace(
        "if cost > remaining {",
        """if cost > remaining && full && fallback {
            original:=len(m.Text)
            m.Text=h.excerpt()
            cost+=len(m.Text)-original
        }
        if cost > remaining {""",
    )
    .replace("return text.String()", "return text.String(),messages")
)
src += (
    pack
    + """
func(b *Bank) Packing(ctx context.Context,q string)(map[string][]Message,error){
    hits,err:=b.rank(ctx,q)
    if err!=nil{return nil,err}
    result:=map[string][]Message{}
    for _,v:=range []string{"control","fallback","compact","both","top1","top3","top5","top8","length","volume","average"}{
        text,ms:=packLong(hits,terms(q),8192,v)
        if len(text)>8192 || v=="length" && text!=packMessages(hits,terms(q),8192){panic("invalid packet")}
        result[v]=ms
    }
    return result,nil
}
"""
)
s = runner.read_text(encoding="utf8")
s = (
    s[: s.index("start = time.Now()")]
    + """packets,err:=bank.Packing(ctx,h.Question)
    if err!=nil{return result,err}
    buf,err:=json.Marshal(packets)
    result.Evidence=string(buf)
    return result,err"""
    + s[s.index("\n}\n\n// Adapt LongMemEval") :]
)
s = s.replace(".locomo/long-%02d.jsonl", ".locomo/assoc/lme-pack-%02d.jsonl")
assert "lme-pack-" in s
if "--ranks" in sys.argv:
    s = s.replace("lme-pack-", "audit-rank-")
    src = (
        focus.read_text(encoding="utf8")
        + """
type auditHit struct { ID, Chunk string }
func(b *Bank) Packing(ctx context.Context,q string)([]auditHit,error){
    hits,err:=b.rank(ctx,q)
    if err!=nil{return nil,err}
    out:=make([]auditHit,len(hits))
    for i,h:=range hits{out[i]=auditHit{h.message.ID,h.excerpt()}}
    return out,nil
}
"""
    )
elif "--general" in sys.argv:
    s = s.replace("lme-pack-", "role-pack-")
overlay = {}
for p, t in [(focus, src), (runner, s)]:
    target = root / (p.name + ".txt")
    target.write_text(t, encoding="utf8")
    overlay[str(p.resolve())] = str(target.resolve())
(root / "longpack.json").write_text(json.dumps({"Replace": overlay}))
