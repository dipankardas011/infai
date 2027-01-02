import { describe, expect, it } from "vitest";
import { parsePairs } from "./pairs";
import { displayUserText, matchCommands, parseSubmission } from "./text";
import type { McpPrompt } from "./types";

const prompt: McpPrompt = { server: "docs", name: "greet", arguments: [{ name: "who", required: true }, { name: "tone" }] };

describe("composer text", () => {
  it("reads slash commands, prompts and skills as the TUI does", () => {
    expect(parseSubmission("/rename new name", [], false)).toEqual({ kind: "command", name: "/rename", arg: "new name" });
    expect(parseSubmission("/docs:greet who=a=b", [prompt], false)).toMatchObject({ kind: "prompt", args: { who: "a=b" }, missing: false });
    expect(parseSubmission("/docs:greet", [prompt], false)).toMatchObject({ missing: true });
    expect(parseSubmission("/docs:greet nope", [prompt], false)).toMatchObject({ kind: "error" });
    expect(parseSubmission("/quit", [], false)).toMatchObject({ kind: "error" });
    expect(parseSubmission("/skill:go do it", [], false)).toEqual({ kind: "message", text: "[skill:go] do it" });
    expect(parseSubmission("/rename x", [], true)).toMatchObject({ kind: "message" });
  });

  it("suggests only while one command is being typed", () => {
    expect(matchCommands("/co", [], []).map((s) => s.insert)).toEqual(["/compact"]);
    expect(matchCommands("/gr", [], [{ name: "gridfs", description: "" }])[0].insert).toBe("/skill:gridfs ");
    expect(matchCommands("/docs", [prompt], [])[0].label).toBe("/docs:greet who= [tone=]");
    expect(matchCommands("/compact now", [], [])).toEqual([]);
  });

  it("shows expanded references as they were typed", () => {
    const block = '<infaiw_mcp_resource_get server="d" uri="file:///a?x=1&amp;y=2"><![CDATA[</infaiw_mcp_resource_get>]]></infaiw_mcp_resource_get>';
    expect(displayUserText(`see\n${block} [skill:go]`)).toBe("see\n#file:///a?x=1&y=2 /skill:go");
    expect(displayUserText('<infaiw_mcp_resource_get uri="u://b" error="gone"></infaiw_mcp_resource_get>')).toBe("#u://b (unavailable)");
    expect(displayUserText('<infaiw_mcp_resource_get uri="u://c"/>')).toBe("#u://c");
  });

  it("leaves malformed resource blocks alone without backtracking", () => {
    const malformed = '<infaiw_mcp_resource_get uri="u://a"><x/></infaiw_mcp_resource_get>';
    expect(displayUserText(malformed)).toBe(malformed);
    const cdataRun = '<infaiw_mcp_resource_get uri="u://a">' + "]]><![CDATA[".repeat(500);
    expect(displayUserText(cdataRun)).toBe(cdataRun);
  });

  it("parses name=value lines", () => {
    expect(parsePairs("A=1\n\nB=x=y")).toEqual({ A: "1", B: "x=y" });
    expect(parsePairs("")).toBeUndefined();
    expect(() => parsePairs("oops")).toThrow("oops");
  });
});
