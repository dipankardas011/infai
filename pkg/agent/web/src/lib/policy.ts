// What a HITL policy means, in words. Mirrors auditor.HITLPolicy.Check: a tool
// without an entry asks, and an MCP tool without one follows "mcp_*".
export type Decision = "allow" | "human" | "deny";

// tui.hitlPolicyTools
export const policyTools = [
  "read",
  "list",
  "glob",
  "grep",
  "read_skill",
  "task_checklist",
  "recall_memories",
  "inspect_memory",
  "write",
  "edit",
  "bash",
  "webfetch",
  "websearch",
  "git_status",
  "delegate_sidecar_loop",
  "delegate_background_sidecar_loop",
  "browser_clients",
  "browser_navigate",
  "browser_read",
  "browser_act",
  "browser_scroll",
  "mcp_*",
];

// The tools that change something or reach outside: those the built-in policy
// asks about (auditor.NewDefaultHITLPolicy). Learning is left out; no custom
// policy can change it.
const acting = ["bash", "write", "edit", "mcp_*", "webfetch", "websearch", "browser_navigate", "browser_act", "delegate_sidecar_loop", "delegate_background_sidecar_loop"];

const decisionOf = (decisions: Record<string, string>, tool: string): Decision => {
  const own = decisions[tool] ?? (tool.startsWith("mcp_") ? decisions["mcp_*"] : undefined);
  return own === "allow" || own === "deny" ? own : "human";
};

export function byDecision(decisions: Record<string, string>): Record<Decision, string[]> {
  const groups: Record<Decision, string[]> = { allow: [], human: [], deny: [] };
  for (const tool of [...new Set([...policyTools, ...Object.keys(decisions)])].sort()) groups[decisionOf(decisions, tool)].push(tool);
  return groups;
}

// Tools that go by one name when they share a decision.
const families: [string, string[]][] = [
  ["MCP tools", ["mcp_*"]],
  ["web", ["webfetch", "websearch"]],
  ["browser", ["browser_navigate", "browser_act"]],
  ["sidecars", ["delegate_sidecar_loop", "delegate_background_sidecar_loop"]],
];

function named(tools: string[]): string[] {
  const family = (tool: string) => families.find(([, members]) => members.includes(tool) && members.every((m) => tools.includes(m)))?.[0];
  return [...new Set(tools.map((t) => family(t) ?? t))];
}

const listed = (names: string[]) => (names.length > 4 ? `${names.slice(0, 3).join(", ")} and ${names.length - 3} more` : names.join(", "));

// tone: how much happens without the reader.
export function policySummary(decisions: Record<string, string>): { text: string; tone: "asks" | "some" | "free" } {
  const tools = [...new Set([...acting, ...Object.keys(decisions).filter((t) => t.startsWith("mcp_"))])];
  const having = (decision: Decision) => tools.filter((t) => decisionOf(decisions, t) === decision);
  const [free, asks, blocked] = [having("allow"), having("human"), having("deny")];
  if (free.length === tools.length) return { text: "acts without asking you", tone: "free" };
  if (asks.length === tools.length) return { text: "asks you before it acts", tone: "asks" };
  if (blocked.length === tools.length) return { text: "blocks every action", tone: "asks" };
  // The largest part first: it is what the policy is mostly about.
  const parts = [
    { names: named(free), say: (list: string) => `runs ${list} on its own` },
    { names: named(asks), say: (list: string) => `asks for ${list}` },
    { names: named(blocked), say: (list: string) => `blocks ${list}` },
  ]
    .filter((p) => p.names.length)
    .sort((a, b) => b.names.length - a.names.length);
  return { text: parts.map((p) => p.say(listed(p.names))).join(" · "), tone: free.length ? "some" : "asks" };
}
