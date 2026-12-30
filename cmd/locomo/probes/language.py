"""Build an isolated LoCoMo binary with benchmark-only access to pre-routing ranks."""

from pathlib import Path
import json
import subprocess

root = Path(".locomo/lang")
root.mkdir(exist_ok=True, parents=True)
Path(".locomo/probes").mkdir(exist_ok=True, parents=True)
(root / "bench.mod").write_text(
    Path("go.mod").read_text() + "\nrequire github.com/rivo/uniseg v0.4.7\n"
)
(root / "bench.sum").write_text(
    Path("go.sum").read_text()
    + """
github.com/rivo/uniseg v0.4.7 h1:WUdvkW8uEhrYfLC4ZzdpI2ztxP1I582+49Oc5Mq64VQ=
github.com/rivo/uniseg v0.4.7/go.mod h1:FN3SvrM+Zdj16jyLfmOkMNblXMcoc8DfTHruCPUcx88=
"""
)
text = subprocess.check_output(["git", "show", "ef0a7b5:focus.go"], text=True)


def patch(src, old, new):
    assert src.count(old) == 1, old
    return src.replace(old, new)


text = patch(
    text,
    "func (b *Bank) rank(ctx context.Context, question string) ([]candidate, error) {",
    """func (b *Bank) rank(ctx context.Context, question string) ([]candidate, error) {
 hits,err:=b.languageRank(ctx,question)
 if err==nil && len(hits)>0{routePolicy(hits,terms(question),0)}
 return hits,err
}
func (b *Bank) languageRank(ctx context.Context, question string) ([]candidate, error) {""",
)
text = patch(
    text,
    "routeDialogue(hits, words)",
    "// The overlay applies the policy after ranking.",
)
text = patch(
    text,
    "func sentences(text string) []string {",
    "func sentences(text string) []string { if useUnicode{return UnicodeSentences(text)}",
)
text = patch(
    text,
    "func routeDialogue(hits []candidate, words []string)",
    "func routePolicy(hits []candidate, words []string, mode int)",
)
text = patch(text, "case temporal:", "case mode==0 && temporal:")
text = patch(
    text,
    "case aggregateQuery(words):",
    "case mode==2 || mode==0 && aggregateQuery(words):",
)
(root / "focus.go").write_text(text)
source = Path("cmd/locomo/focus_trial.go")
trial = patch(
    source.read_text(),
    "var evidence, question string",
    """if variant=="lang-build" && os.Getenv("LANG_UAX")=="1" {
 var inputs []string
 for _,page:=range pages{for _,m:=range page{for _,part:=range memo.UnicodeSentences(m.Text){
 inputs=append(inputs,m.Speaker+": "+part+"\\n")
 }}}
 if _,err:=embed(ctx,inputs);err!=nil{return nil,err}
 }
 var evidence, question string""",
)
(root / "trial.go").write_text(trial)
overlay = {
    "focus.go": str(root / "focus.go"),
    str(source): str(root / "trial.go"),
    "language_overlay.go": "cmd/locomo/probes/language.go.txt",
    "language_overlay_test.go": "cmd/locomo/probes/language_test.go.txt",
}
(root / "overlay.json").write_text(json.dumps({"Replace": overlay}))
subprocess.run(
    [
        "go",
        "test",
        "-modfile=.locomo/lang/bench.mod",
        "-overlay=.locomo/lang/overlay.json",
        ".",
        "-run",
        "TestLanguage",
    ],
    check=True,
)
subprocess.run(
    [
        "go",
        "build",
        "-modfile=.locomo/lang/bench.mod",
        "-overlay=.locomo/lang/overlay.json",
        "-o",
        ".locomo/lang/language.exe",
        "./cmd/locomo",
    ],
    check=True,
)
