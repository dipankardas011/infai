// Text rules shared with the TUI: slash commands and references.
import type { McpPrompt } from "./types.ts";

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
  { name: "/timeline", help: "open the line map, to branch from an earlier point", session: true },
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
