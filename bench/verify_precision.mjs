// Cross-check the live library results against the pinned upstream TypeScript.
// Only the transport is replaced. The provider returns the raw Bank.Lookup IDs.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";
import { runInNewContext } from "node:vm";

const read = p => JSON.parse(readFileSync(".locomo/bench/" + p + ".json", "utf8"));
const mode = process.argv[2] ?? "lookup";
assert.ok(["lookup","selected","plain"].includes(mode));
const report = read("precision-"+mode);
const rev = "61a712a1754e7d27b6dee42da32a2c214b003ece";
assert.equal(report.summary.revision, rev);
const source = p => execFileSync("git", ["-C", ".locomo/pmb", "show", rev + ":" + p], {encoding:"utf8"});
const fixture = name => JSON.parse(source("fixtures/" + name + ".json"));
function block(text, begin, end) {
    const a = text.indexOf(begin), b = text.indexOf(end, a);
    assert.ok(a >= 0 && b > a, begin);
    return text.slice(a,b);
}
function compile(src) {
    return runInNewContext(stripTypeScriptTypes(src), {});
}

const base = source("src/adapters/baseAdapter.ts");
// Supply only the local provider configuration. No HTTP requests or seeding.
const Adapter = compile("const providerConfigs={memo:{supportsMultiScope:true}},process={env:{}};\n" +
    sourceBody(base) + "\nBaseAdapter");
function sourceBody(src) {
    return src.slice(src.indexOf("export type ProviderName")).replaceAll("export ", "")
        .replace("constructor(public readonly providerName: ProviderName) {",
            "constructor(providerName) { this.providerName = providerName;");
}
const adapter = new Adapter("memo");
adapter.loadFixture(fixture("beliefs.seed"));
const ranked = read(mode === "lookup" ? "ranked" : "plain-ranked");
const field = {lookup:"Lookup",selected:"Selected",plain:"Ranked"}[mode];
let index = 0;
for (const session of [false, true]) {
    const src = source("src/" + (session ? "session-" : "") + "retrieval.external.eval.test.ts");
    const persona = compile('const USER_ID="test-user";' +
        block(src, "const EVAL_PERSONA:", "\n};") + "\n}; EVAL_PERSONA");
    const checks = block(src, "const pinned = JSON.parse(ctx.pinnedFactsJson)",
        session ? "const goldSet =" : "const expectedRelevant =");
    const evaluate = compile("((ctx, tc, turn) => {" + checks + "return failures;})");
    for (const tc of fixture((session ? "session-" : "") + "retrieval.cases")) {
        for (const turn of session ? tc.turns : [tc]) {
            const row = report.rows[index], raw = ranked[index++];
            const id = session ? tc.caseId + "/" + turn.turnIndex : tc.caseId;
            assert.equal(row.id, id);
            assert.equal(raw.ID, id);
            adapter.searchText = async (_, query, opts) => (raw[field] ?? [])
                .slice(0,opts.limit).map(id => adapter.seedIndex.get(id));
            const ctx = await adapter.buildContext(turn.userId ?? "test-user", turn.scope,
                session ? turn.userMessage : turn.query, persona, turn.budget);
            const failures = evaluate(ctx, tc, turn);
            assert.equal(failures.length === 0, row.correct, id);
            for (const [field,key] of [["pinnedFactsJson","pinned"],["relevantBeliefsJson","relevant"],["openQuestionsJson","questions"]]) {
                assert.deepEqual(JSON.parse(ctx[field]).map(x=>x.id), row[key],id);
            }
            if (turn.createBeliefAtTurn) adapter.loadFixture([turn.createBeliefAtTurn]);
            const change = turn.updateBeliefAtTurn;
            if (change) adapter.seedIndex.get(change.beliefId).aliases.push(...change.addAliases);
        }
    }
}
assert.equal(index,89);
assert.equal(report.rows.length,index);
assert.equal(ranked.length,index);
console.log("Verified upstream context IDs and assertions for", index, "cases");
