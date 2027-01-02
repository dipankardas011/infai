import { describe, expect, it } from "vitest";
import { byDecision, policySummary, policyTools } from "./policy";

const set = (decision: string, tools: string) => Object.fromEntries(tools.split(" ").map((t) => [t, decision]));
const all = (decision: string) => set(decision, policyTools.join(" "));

describe("HITL policy in words", () => {
  it("treats an unlisted tool as asking, as the engine does", () => {
    expect(byDecision({}).human).toHaveLength(policyTools.length);
    expect(policySummary({ read: "allow", grep: "allow" })).toEqual({ text: "asks you before it acts", tone: "asks" });
  });

  it("says first what a policy mostly does", () => {
    const readonly = set("deny", "bash write edit mcp_* webfetch websearch delegate_sidecar_loop delegate_background_sidecar_loop");
    expect(policySummary(readonly)).toEqual({ text: "blocks bash, write, edit and 3 more · asks for browser", tone: "asks" });
    const builder = set("allow", "write edit webfetch websearch delegate_sidecar_loop delegate_background_sidecar_loop");
    expect(policySummary(builder)).toEqual({ text: "runs write, edit, web, sidecars on its own · asks for bash, MCP tools, browser", tone: "some" });
  });

  it("tells a free policy from one that blocks", () => {
    expect(policySummary(all("allow"))).toEqual({ text: "acts without asking you", tone: "free" });
    expect(policySummary({ ...all("deny"), read: "allow" }).text).toBe("blocks every action");
  });

  it("names the tools of a family that do not share a decision", () => {
    expect(policySummary({ webfetch: "allow" }).text).toContain("runs webfetch on its own");
    expect(policySummary({ ...all("allow"), mcp_db_drop: "human" })).toMatchObject({ text: expect.stringContaining("asks for mcp_db_drop"), tone: "some" });
  });
});
