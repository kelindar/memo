"""Offline instrumentation of the real packer to measure source-turn recall."""

import json
from pathlib import Path
import subprocess

root = Path(".locomo/assoc")
src = Path("focus.go").read_text()
signature = (
    "func packMessages(hits []candidate, query []string, remaining int) string {"
)
assert src.count(signature) == 1
src = (
    src.replace(
        signature,
        signature
        + """
    text,_:=packIDs(hits,query,remaining)
    return text
}
func packIDs(hits []candidate,query []string,remaining int)(string,[]string){
    var ids []string
""",
    )
    .replace(
        "messages = append(messages, m)",
        "messages = append(messages, m); ids=append(ids,m.ID)",
    )
    .replace("return text.String()", "return text.String(),ids")
)
(root / "coverage.go.txt").write_text(src)
text = Path("cmd/locomo/probes/assoc.go.txt").read_text()
text = text.replace(
    "prototype byte) string {", "prototype byte) (string,[]string) {"
).replace("return packMessages(hits, words, 8192)", "return packIDs(hits, words, 8192)")
text = (
    text.replace("Micros   int64", "Micros   int64\n IDs []string")
    .replace("evidence := idx.rerank", "evidence,ids := idx.rerank")
    .replace(
        "time.Since(start)).Microseconds()}", "time.Since(start)).Microseconds(),ids}"
    )
)
text = text.replace(
    "if packMessages(hs, words, 8192) != base[i].Evidence {",
    """start=time.Now()
    control,ref:=packIDs(hs,words,8192)
    out["neutral"]=append(out["neutral"],packet{i,control,(elapsed+time.Since(start)).Microseconds(),ref})
    if control!=base[i].Evidence {""",
)
text = text.replace(
    "os.WriteFile(path(v), data", 'os.WriteFile(".locomo/assoc/"+v+"-"+id+".json", data'
)
text += """
func (b *Bank) TrackedContext(ctx context.Context, question string)(string,[]string,error){
 hs,err:=b.rank(ctx,question)
 if err!=nil{return "",nil,err}
 e,ids:=packIDs(hs,terms(question),8192)
 return e,ids,nil
}
"""
(root / "tracked.go.txt").write_text(text)
overlay = {
    "Replace": {
        "focus.go": str(root / "coverage.go.txt"),
        "assoc_overlay.go": str(root / "tracked.go.txt"),
    }
}
(root / "track.json").write_text(json.dumps(overlay))
subprocess.run(
    [
        "go",
        "build",
        "-overlay=.locomo/assoc/track.json",
        "-o",
        str(root / "track.exe"),
        "./cmd/locomo",
    ],
    check=True,
)
