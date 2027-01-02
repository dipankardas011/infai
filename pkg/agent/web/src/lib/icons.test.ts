import { describe, expect, it } from "vitest";
import { agentIcon, toolIcon } from "./icons";

describe("icons", () => {
  it("follows the TUI's marks", () => {
    expect(["interactive", "sidecar_loop", "experience_loop", undefined].map(agentIcon)).toEqual(["interactive", "sidecar", "brain", "interactive"]);
    const tools = ["bash", "delegate_sidecar_loop", "mcp_grafana_query", "recall_memories", "websearch", "webfetch"];
    expect(tools.map(toolIcon)).toEqual(["tool", "child", "plug", "brain", "search", "fetch"]);
  });
});
