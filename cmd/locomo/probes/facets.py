"""Generate search packets via an overlay using the library's actual Table and ranker."""

from pathlib import Path
import json
import sys

root = Path(".locomo/retry")
ds = sys.argv[1]
assert ds in ("locomo", "longmemeval")
mode = (
    "anchor"
    if "--anchor" in sys.argv
    else "volume" if "--volume" in sys.argv else "fusion"
)
if "--adaptive" in sys.argv:
    mode = "adaptive"
n = 20 if ds == "longmemeval" else 40


def load(p):
    return json.loads(p.read_bytes())


if "--collect" in sys.argv:
    if ds == "longmemeval":
        data = {
            r["question_id"]: json.loads(r["evidence"])
            for r in map(
                json.loads, (root / "fusion-00.jsonl").read_bytes().splitlines()
            )
        }
    else:
        data = {
            k: v for p in root.glob("fusion-conv-*.json") for k, v in load(p).items()
        }
    changed = 0
    for i in range(1, n + 1):
        p = root / f"{ds}-{i}.json"
        packets = {}
        queries = {}
        for x in load(p):
            r = data.pop(x["id"])
            assert r["Control"] == x["packet"]
            assert 0 < len(r["Packet"].encode()) <= 8192
            changed += r["Packet"] != x["packet"]
            packets[x["id"]] = r["Packet"]
            queries[x["id"]] = r["Query"][:512]
        if "--verify" in sys.argv:
            if (
                load(p.with_suffix("." + mode)) != packets
                or load(p.with_suffix(".queries")) != queries
            ):
                raise ValueError(f"packet or query changed in {p} ({mode})")
        elif "--queries" in sys.argv:
            assert load(p.with_suffix("." + mode)) == packets
            assert all(len(q) == 512 for q in queries.values())
            p.with_suffix(".queries").write_text(json.dumps(queries))
        else:
            p.with_suffix("." + mode).write_text(json.dumps(packets))
    assert not data
    print(ds, changed, "changed")
    sys.exit()

plans = {}
if mode in ("anchor", "volume", "adaptive"):
    for i in range(1, n + 1):
        for x in load(root / f"{ds}-{i}.json"):
            plans[x["q"]["question"]] = {"Queries": []}
else:
    for i in range(1, n + 1):
        for p in load(root / f"{ds}-{i}.retry-facets.scores"):
            assert len(p["Queries"]) == len(p["Vectors"] or [])
            plans.setdefault(p["Question"], p)
(root / f"{ds}.{mode}.plans").write_text(json.dumps(plans))
print(
    ds,
    len(plans),
    "unique",
    sum(bool(p["Queries"]) for p in plans.values()),
    "expanded",
)

focus = Path("focus.go")
runner = Path("cmd/locomo/longmem.go")
src = focus.read_text().replace('"math"', '"math"\n"os"\n"encoding/json"')
src += """
type facet struct{Queries []string; Vectors [][]float32}
var plans=func() map[string]facet{
    data,err:=os.ReadFile(".locomo/retry/DATASET.plans")
    if err!=nil{panic(err)}
    var all map[string]facet
    if err=json.Unmarshal(data,&all);err!=nil{panic(err)}
    return all
}()
type packetPair struct{ Control, Packet string; Query []float32 }
func(b *Bank)FacetPacket(ctx context.Context,q string)(packetPair,error){
    var out packetPair
    plan,ok:=plans[q]
    if !ok{return out,errors.New("missing plan")}
    main,err:=b.rank(ctx,q)
    if err!=nil{return out,err}
    vs,err:=b.embed(ctx,[]string{queryPrefix+q})
    if err!=nil{return out,err}
    out.Query=vs[0]
    out.Control=packMessages(main,terms(q),8192)
    lists:=[][]candidate{main}
    for j,s:=range plan.Queries{
        hits,err:=b.rankVector(ctx,s,plan.Vectors[j])
        if err!=nil{return out,err}
        lists=append(lists,hits)
    }
    merged:=interleave(lists)
    if len(plan.Queries)>0{balance(merged,8192)}
    out.Packet=packMessages(merged,terms(q),8192)
    return out,nil
}
func(b *Bank) Associations(ctx context.Context,id string,questions []string,_ [][]Message,_ [][]float32)error{
    pairs:=map[string]packetPair{}
    for i,q:=range questions{
        p,err:=b.FacetPacket(ctx,q)
        if err!=nil{return err}
        pairs[fmt.Sprintf("%s/%d",id,i)]=p
    }
    raw,err:=json.Marshal(pairs)
    if err!=nil{return err}
    return os.WriteFile(".locomo/retry/fusion-"+id+".json",raw,0600)
}
""".replace(
    "DATASET", ds + "." + mode
)
if mode == "adaptive":
    start = src.index("    lists:=[][]candidate{main}")
    end = src.index("    return out,nil", start)
    src = (
        src[:start]
        + """
    _ = plan
    adaptRank(main)
    out.Packet=packMessages(main,terms(q),8192)
"""
        + src[end:]
    )
    src += """
// Estimate typical byte cost per speaker. Reduce the length penalty
// linearly from the median chunk similarity to the best match.
func adaptRank(hits []candidate) {
    sizes:=map[string][]int{}
    similarities:=make([]float64,len(hits))
    for i,h:=range hits{
        who:=h.message.Speaker
        sizes[who]=append(sizes[who],len(h.message.Text))
        similarities[i]=h.chunkScore
    }
    if len(sizes)<2{return}
    typical:=map[string]float64{}
    shortest:=math.Inf(1)
    for who,lens:=range sizes{
        slices.Sort(lens)
        n:=len(lens)
        typical[who]=max(1,float64(lens[(n-1)/2]+lens[n/2])/2)
        shortest=min(shortest,typical[who])
    }
    slices.Sort(similarities)
    n:=len(hits)
    center:=(similarities[(n-1)/2]+similarities[n/2])/2
    peak:=similarities[n-1]
    if peak==center{return}
    for i,h:=range hits{
        relevance:=max(0,(h.chunkScore-center)/(peak-center))
        cost:=typical[h.message.Speaker]/shortest
        hits[i].score=float64(i)*(1+(cost-1)*(1-relevance))
    }
    slices.SortStableFunc(hits,func(a,b candidate)int{return cmp.Compare(a.score,b.score)})
}
"""
if mode == "volume":
    src = src.replace(
        "if len(plan.Queries)>0{balance(merged,8192)}", "balance(merged,8192)"
    )
if mode == "anchor":
    src = src.replace(
        "packMessages(merged,terms(q),8192)",
        "packMessages(nearby(merged),terms(q),8192)",
    )
s = runner.read_text()
s = (
    s[: s.index("start = time.Now()")]
    + """pair,err:=bank.FacetPacket(ctx,h.Question)
    if err!=nil{return result,err}
    buf,err:=json.Marshal(pair)
    result.Evidence=string(buf)
    return result,err"""
    + s[s.index("\n}\n\n// Adapt LongMemEval") :]
)
s = s.replace(".locomo/long-%02d.jsonl", ".locomo/retry/fusion-%02d.jsonl")
overlay = {}
for p, t in [(runner, s), (focus, src)]:
    target = root / ("fusion-" + p.name + ".txt")
    target.write_text(t, encoding="utf8")
    overlay[str(p.resolve())] = str(target.resolve())
(root / "fusion.json").write_text(json.dumps({"Replace": overlay}))
