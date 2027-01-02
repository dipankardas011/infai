import { describe, expect, it } from "vitest";
import { describeTool, diffLines, groupEntries, groupRows, summarise, type ToolItem } from "./notebook";
import type { Item } from "./timeline";

let id = 0;
const user = (text: string): Item => ({ id: ++id, kind: "user", text, images: 0 });
const say = (text: string): Item => ({ id: ++id, kind: "assistant", text, open: false });
const think = (text: string): Item => ({ id: ++id, kind: "reasoning", text, open: false });
const tool = (name: string, args: object, status: ToolItem["status"] = "success"): ToolItem => ({
  id: ++id,
  kind: "tool",
  callId: `c${id}`,
  name,
  args: JSON.stringify(args),
  status,
});
const shape = (items: Item[]) =>
  groupRows(items).map((r) => [r.before.map((b) => b.kind), r.tools.length, r.after.map((b) => b.kind)]);

describe("entry grouping", () => {
  it("starts an entry at each request and numbers them", () => {
    const entries = groupEntries([user("a"), say("x"), user("b"), say("y"), say("z")]);
    expect(entries.map((e) => [e.n, e.items.length])).toEqual([
      [1, 1],
      [2, 2],
    ]);
  });

  it("does not number a background agent's report as a request", () => {
    const report = "[sidecar_loop audit (00000000-0000-0000-0000-000000000101) completed]\n[acceptance_script success]\nAll good.";
    const [entry, ...rest] = groupEntries([user("a"), user(report)]);
    expect(rest).toEqual([]);
    expect(entry.items).toMatchObject([{ kind: "report", name: "audit", gate: "pass", body: "All good." }]);
  });

  it("keeps what precedes the first request in an unnumbered entry", () => {
    const entries = groupEntries([tool("bash", { command: "ls" }), user("a")]);
    expect(entries.map((e) => [e.key === 0, e.n, e.items.length])).toEqual([
      [true, 0, 1],
      [false, 1, 0],
    ]);
  });

  it("puts consecutive calls, with reasoning between them, in one fold beside the prose before", () => {
    const read = () => tool("read", { path: "a" });
    expect(shape([say("let me look"), read(), think("hm"), read(), say("done")])).toEqual([
      [["assistant", "reasoning"], 2, []],
      [["assistant"], 0, []],
    ]);
  });

  it("sets a leading fold beside the prose that follows it", () => {
    const read = () => tool("read", { path: "a" });
    expect(shape([think("t"), read(), say("one"), read(), say("two")])).toEqual([
      [["reasoning"], 1, ["assistant"]],
      [[], 1, ["assistant"]],
    ]);
  });
});

describe("tool summarising", () => {
  it("tells each call by its meaningful argument, never as JSON", () => {
    expect(describeTool("bash", JSON.stringify({ command: "\nnpm test\necho" }))).toMatchObject({ verb: "run", target: "npm test" });
    expect(describeTool("grep", JSON.stringify({ pattern: "TODO", path: "src" }))).toMatchObject({ target: "TODO in src" });
    expect(describeTool("mcp_grafana-kubmin_query_prometheus", JSON.stringify({ datasourceUid: "x", expr: "up" }))).toMatchObject({
      verb: "grafana-kubmin · query_prometheus",
      target: "up",
    });
    expect(describeTool("other", JSON.stringify({ input: { query: "deep" } })).target).toBe("deep");
    expect(describeTool("bash", '{"comm').target).toBe("");
  });

  it("counts changed lines", () => {
    expect(describeTool("edit", JSON.stringify({ path: "a", old_string: "a\nb\nc", new_string: "a\nB\nB2\nc" }))).toMatchObject({
      added: 2,
      removed: 1,
    });
    expect(diffLines("a\nb", "a\nb").every((l) => l.mark === " ")).toBe(true);
    expect(diffLines("x\nkeep\ny", "keep").map((l) => l.mark + l.text)).toEqual(["-x", " keep", "-y"]);
  });

  it("sums a run in plain words, files once, denials apart", () => {
    const edit = { path: "a", old_string: "1", new_string: "2" };
    const s = summarise([
      tool("bash", { command: "a" }),
      tool("bash", { command: "b" }, "error"),
      tool("bash", { command: "c" }, "denied"),
      tool("edit", edit),
      tool("edit", edit),
    ]);
    expect(s).toMatchObject({ text: "ran 2 commands · edited 1 file", failed: 1, denied: 1, added: 2, removed: 2 });
  });
});
