"""Benchmark-only selective embedding, built on the coverage overlay."""

from pathlib import Path
import json
import subprocess
import sys

root = Path(".locomo/assoc")
subprocess.run([sys.executable, "cmd/locomo/probes/coverage.py"], check=True)
overlay = json.loads((root / "track.json").read_text())
files = overlay["Replace"]
files["retain_overlay_test.go"] = "cmd/locomo/probes/retain_test.go.txt"
files["retain_overlay.go"] = "cmd/locomo/probes/retain.go.txt"


def modify(name, patches):
    source = Path(files.get(name, name)).read_text()
    for old, new in patches:
        assert source.count(old) == 1, old
        source = source.replace(old, new)
    dest = root / ("retain-" + name + ".txt")
    dest.write_text(source)
    files[name] = str(dest)


modify(
    "memo.go",
    [
        (
            "type Bank struct {",
            """type Bank struct {
    selected map[string]byte
    lexical []candidate
    inputCount int
""",
        )
    ],
)
modify(
    "record.go",
    [
        ("var pending []Message", "var ordinals [][]byte\n var pending []Message"),
        (
            "parts := sentences(m.Text)",
            """parts,ids,err:=selectParts(sentences(m.Text),b.selected)
 if err!=nil{return err}
 ordinals=append(ordinals,ids)""",
        ),
        (
            "vectors, err := b.embed(ctx, inputs)",
            "b.inputCount+=len(inputs)\n vectors, err := b.embed(ctx, inputs)",
        ),
        ("for i, n := range counts {", "for i,n:=range counts { if n==0{continue}"),
        (
            "vectors = vectors[n:]",
            """memories[i].chunks=append(append([]byte{byte(n)},ordinals[i]...),memories[i].chunks...)
 vectors = vectors[n:]""",
        ),
        (
            "if err := row.Set(name, v);",
            'if counts[i]==0 && (name=="embedding"||name=="chunks"){continue}\n if err := row.Set(name, v);',
        ),
    ],
)
modify(
    "focus.go",
    [
        (
            "score, lo, hi, err := bestChunk(data, query)",
            """if len(data)==0{continue}
 n:=int(data[0])
 if n==0||len(data)<=n+1{return nil,fmt.Errorf("invalid ordinal prefix")}
 ids:=data[1:1+n]
 score,lo,hi,err:=bestChunk(data[1+n:], query)""",
        ),
        (
            "hits = append(hits, candidate{message: m,",
            """if lo<0 || hi<=lo || hi>n{return nil,fmt.Errorf("invalid chunk span")}
 lo,hi=int(ids[lo]),int(ids[hi-1])+1
 hits = append(hits, candidate{message: m,""",
        ),
        ("if len(hits) == 0 {", "if len(hits)==0 && len(b.lexical)==0 {"),
        (
            "addKeywords(hits, words)",
            "hits=append(hits,b.lexical...)\n addKeywords(hits, words)",
        ),
    ],
)
(root / "retain.json").write_text(json.dumps(overlay))
subprocess.run(
    [
        "go",
        "test",
        "-overlay=.locomo/assoc/retain.json",
        ".",
        "-run",
        "TestSelectiveEmbedding",
    ],
    check=True,
)
subprocess.run(
    [
        "go",
        "build",
        "-overlay=.locomo/assoc/retain.json",
        "-o",
        str(root / "retain.exe"),
        "./cmd/locomo",
    ],
    check=True,
)
