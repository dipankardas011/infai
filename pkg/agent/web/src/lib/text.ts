// Text rules shared with the TUI: slash commands, references, and the timeline
// tree.
import type { McpPrompt, TimelineEvent } from "./types.ts";

export interface Command {
  name: string;
  args?: string;
  help: string;
  // Runs only inside an open session.
  session?: boolean;
}

export const commands: Command[] = [
  { name: "/new", help: "start a clean session" },
  { name: "/sessions", help: "open, close, delete or rename sessions" },
  { name: "/model", help: "switch the active model", session: true },
  { name: "/rename", args: "<name>", help: "rename the active session", session: true },
  { name: "/compact", help: "compact conversation context", session: true },
  { name: "/timeline", help: "branch from an earlier event", session: true },
  { name: "/report", help: "download the full timeline as an HTML report", session: true },
  { name: "/stats", help: "session stats", session: true },
  { name: "/close", help: "close the session and release its MCP processes", session: true },
  { name: "/delete", help: "delete the session for good", session: true },
  { name: "/providers", help: "provider login, logout and models" },
  { name: "/mcp", help: "manage MCP servers" },
  { name: "/policies", help: "manage tool policies" },
  { name: "/browser", help: "browser extension status" },
  { name: "/persona", help: "write your persona" },
  { name: "/help", help: "keys and commands" },
];

// The commands that only open a page.
export const pages: Record<string, string> = {
  "/new": "/",
  "/sessions": "/",
  "/providers": "/providers",
  "/mcp": "/mcp",
  "/policies": "/policies",
  "/browser": "/browser",
  "/persona": "/persona",
  "/help": "/help",
};

export const commandEvent = "infaiw:command";

export const promptName = (p: McpPrompt) => `/${p.server}:${p.name}`;

export const promptHint = (p: McpPrompt) =>
  (p.arguments ?? [])
    .filter((a) => a.name)
    .map((a) => (a.required ? `${a.name}=` : `[${a.name}=]`))
    .join(" ");

export interface Suggestion {
  insert: string;
  label: string;
  help: string;
}

// The menu under the message box, for a text that is one unfinished command.
export function matchCommands(
  input: string,
  prompts: McpPrompt[],
  skills: { name: string; description: string }[],
): Suggestion[] {
  if (!input.startsWith("/") || /\s/.test(input)) return [];
  return [
    ...skills
      .filter((s) => `/skill:${s.name}`.startsWith(input) || `/${s.name}`.startsWith(input))
      .map((s) => ({ insert: `/skill:${s.name} `, label: `/skill:${s.name}`, help: s.description })),
    ...commands
      .filter((c) => c.name.startsWith(input))
      .map((c) => ({ insert: c.args ? `${c.name} ` : c.name, label: [c.name, c.args].filter(Boolean).join(" "), help: c.help })),
    ...prompts
      .filter((p) => promptName(p).startsWith(input))
      .map((p) => ({ insert: `${promptName(p)} `, label: `${promptName(p)} ${promptHint(p)}`, help: p.description ?? "" })),
  ];
}

export type Submission =
  | { kind: "message"; text: string }
  | { kind: "command"; name: string; arg: string }
  | { kind: "prompt"; prompt: McpPrompt; args: Record<string, string>; missing: boolean }
  | { kind: "error"; message: string };

// What pressing Enter on a composer text means.
export function parseSubmission(text: string, prompts: McpPrompt[], hasImages: boolean): Submission {
  const trimmed = text.trim();
  if (!trimmed.startsWith("/") || trimmed.startsWith("/skill:") || hasImages) {
    return { kind: "message", text: trimmed.replace(/\/skill:([A-Za-z0-9._-]+)/g, "[skill:$1]") };
  }
  const [name, ...fields] = trimmed.split(/\s+/);
  const prompt = prompts.find((p) => promptName(p) === name);
  if (prompt) {
    const args: Record<string, string> = {};
    for (const field of fields) {
      const cut = field.indexOf("=");
      if (cut < 1) return { kind: "error", message: `usage: ${name} [key=value ...]` };
      args[field.slice(0, cut)] = field.slice(cut + 1);
    }
    const missing = (prompt.arguments ?? []).some((a) => a.required && !args[a.name]?.trim());
    return { kind: "prompt", prompt, args, missing };
  }
  const command = commands.find((c) => c.name === name);
  if (!command || (!command.args && fields.length > 0)) return { kind: "error", message: `unknown command "${trimmed}"` };
  return { kind: "command", name, arg: trimmed.slice(name.length).trim() };
}

const entities: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'", "#34": '"', "#39": "'" };

// session.resourceBlock: an expanded #uri reference is shown as it was typed.
const resourceBlock =
  /<infaiw_mcp_resource_get\b([^>]*?)(?:\/>|>(?:<!\[CDATA\[[\s\S]*?\]\]>|[^<])*<\/infaiw_mcp_resource_get>)/g;

export function displayUserText(text: string): string {
  return text
    .replace(resourceBlock, (_, attributes: string) => {
      const uri = /uri="([^"]*)"/.exec(attributes)?.[1] ?? "";
      const plain = uri.replace(/&(amp|lt|gt|quot|apos|#34|#39);/g, (_m, e: string) => entities[e]);
      return `#${plain}${attributes.includes(' error="') ? " (unavailable)" : ""}`;
    })
    .replace(/\[skill:([A-Za-z0-9._-]+)\]/g, "/skill:$1");
}

export const oneLine = (text: string, max = 200) => {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > max ? `${flat.slice(0, max)}…` : flat;
};

export const nilId = "00000000-0000-0000-0000-000000000000";

export interface TreeRow {
  event: TimelineEvent;
  depth: number;
  fork: "" | "branch" | "original";
  role: string;
  text: string;
  head: boolean;
}

function describe(event: TimelineEvent, toolNames: Map<string, string>): { role: string; text: string }[] {
  const { record, preview } = event;
  if (!record) {
    const badges = [
      preview?.image_count ? `[${preview.image_count} image(s)]` : "",
      preview?.artifact_count ? `[${preview.artifact_count} generated]` : "",
    ];
    const text = [preview?.text, ...badges].filter(Boolean).join(" ");
    return [{ role: preview?.role || "assistant", text: text || "content unavailable" }];
  }
  const message = record.message;
  if (!message) {
    const text = record.compaction ? `context compacted: ${record.compaction.summary}` : record.text;
    return [{ role: "assistant", text: oneLine(text || event.kind.replaceAll("_", " ")) }];
  }
  const content = message.content ?? "";
  if (message.role === "user") return [{ role: "user", text: oneLine(displayUserText(content)) }];
  if (message.role === "tool") {
    if (toolNames.get(message.tool_call_id ?? "") === "task_checklist") return [{ role: "event", text: "task checklist updated" }];
    return [{ role: "tool result", text: oneLine(content) }];
  }
  const rows: { role: string; text: string }[] = [];
  if (message.reasoning_content) rows.push({ role: "thinking", text: oneLine(message.reasoning_content) });
  if (content) rows.push({ role: "assistant", text: oneLine(content) });
  for (const call of message.tool_calls ?? []) {
    if (call.function.name === "task_checklist") continue;
    rows.push({ role: "tool call", text: oneLine(`${call.function.name} ${call.function.arguments}`) });
  }
  return rows.length ? rows : [{ role: "assistant", text: "empty response" }];
}

// The branch tree in reading order; a fork indents its children.
export function timelineRows(events: TimelineEvent[], head: string): TreeRow[] {
  const children = new Map<string, TimelineEvent[]>();
  const toolNames = new Map<string, string>();
  for (const event of events) {
    const parent = event.parent_id || nilId;
    const siblings = children.get(parent);
    if (siblings) siblings.push(event);
    else children.set(parent, [event]);
    for (const call of event.record?.message?.tool_calls ?? []) toolNames.set(call.id, call.function.name);
  }
  for (const list of children.values()) {
    list.sort((a, b) => Number(!!b.branch_from) - Number(!!a.branch_from) || a.id.localeCompare(b.id));
  }
  const rows: TreeRow[] = [];
  const seen = new Set<string>();
  // A stack, not recursion: a long linear session is thousands of events deep.
  const visit = (roots: TimelineEvent[]) => {
    const stack = roots.map((event) => ({ event, depth: 0, fork: "" as TreeRow["fork"] })).reverse();
    while (stack.length) {
      const { event, depth, fork } = stack.pop()!;
      if (seen.has(event.id)) continue;
      seen.add(event.id);
      const displays = describe(event, toolNames);
      displays.forEach((d, i) =>
        rows.push({ ...d, event, depth, fork: i ? "" : fork, head: event.id === head && i === displays.length - 1 }),
      );
      const next = children.get(event.id) ?? [];
      const forked = next.length > 1;
      for (let i = next.length - 1; i >= 0; i--) {
        stack.push({
          event: next[i],
          depth: depth + (forked ? 1 : 0),
          fork: forked ? (next[i].branch_from ? "branch" : "original") : "",
        });
      }
    }
  };
  visit(children.get(nilId) ?? []);
  visit(events.filter((e) => !seen.has(e.id)));
  return rows;
}
