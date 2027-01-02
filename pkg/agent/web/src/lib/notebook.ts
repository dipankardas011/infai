// How the transcript is laid out as a notebook: one entry per request, runs of
// tool calls folded into margin notes, and each call told in one line.
import { sidecarAnswer } from "./map.ts";
import type { Item } from "./timeline.ts";

export type UserItem = Extract<Item, { kind: "user" }>;
export type ToolItem = Extract<Item, { kind: "tool" }>;
// A background agent answers as a user message; it is not a request of yours.
export type ReportItem = { kind: "report"; id: number } & Omit<NonNullable<ReturnType<typeof sidecarAnswer>>, "id">;
export type Block = Exclude<Item, UserItem | ToolItem> | ReportItem;

export interface Entry {
  // The request's item id; 0 for what came before the first request.
  key: number;
  // 1-based request number; 0 when there is no request.
  n: number;
  user?: UserItem;
  items: (Item | ReportItem)[];
}

// A stretch of the page with the margin note beside it.
export interface Row {
  key: number;
  before: Block[];
  tools: ToolItem[];
  // Prose that followed a fold which had no prose of its own to sit beside.
  after: Block[];
}

export function groupEntries(items: Item[]): Entry[] {
  const entries: Entry[] = [];
  let n = 0;
  for (const item of items) {
    const report = item.kind === "user" ? sidecarAnswer(item.text) : undefined;
    if (item.kind === "user" && !report) entries.push({ key: item.id, n: ++n, user: item, items: [] });
    else {
      if (!entries.length) entries.push({ key: 0, n: 0, items: [] });
      entries[entries.length - 1].items.push(report ? { ...report, kind: "report", id: item.id } : (item as Exclude<Item, UserItem>));
    }
  }
  return entries;
}

// Consecutive calls share a row. Reasoning between two calls does not part
// them; anything else the reader sees does.
export function groupRows(items: Entry["items"]): Row[] {
  const rows: Row[] = [];
  let row: Row | undefined;
  let closed = false;
  const start = (key: number) => {
    row = { key, before: [], tools: [], after: [] };
    closed = false;
    rows.push(row);
    return row;
  };
  for (const item of items) {
    if (item.kind === "user") continue;
    if (item.kind === "tool") {
      (!row || closed ? start(item.id) : row).tools.push(item);
    } else if (item.kind === "reasoning") {
      (!row || closed ? start(item.id) : row).before.push(item);
    } else if (!row || closed) {
      start(item.id).before.push(item);
    } else if (!row.tools.length) {
      row.before.push(item);
    } else if (row.before.every((b) => b.kind === "reasoning")) {
      row.after.push(item);
      closed = true;
    } else {
      start(item.id).before.push(item);
    }
  }
  return rows;
}

export type ToolKind = "command" | "edit" | "write" | "read" | "search" | "agent" | "call";

export interface ToolLine {
  kind: ToolKind;
  verb: string;
  target: string;
  added?: number;
  removed?: number;
}

export function parseArgs(args: string): Record<string, unknown> {
  try {
    const value: unknown = JSON.parse(args);
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

// "mcp_server_tool" reads as "server · tool".
export function toolName(name: string): string {
  const mcp = /^mcp_([^_]+)_(.+)$/.exec(name);
  return mcp ? `${mcp[1]} · ${mcp[2]}` : name;
}

export const firstLine = (text: string, max = 300) => {
  const line = text.split("\n").find((l) => l.trim())?.trim() ?? "";
  return line.length > max ? `${line.slice(0, max)}…` : line;
};

const meaningful = ["command", "query", "expr", "logql", "path", "url", "pattern", "name", "title", "message", "task", "text", "action"];

function mainArgument(args: Record<string, unknown>): string {
  const strings = Object.entries(args).filter((e): e is [string, string] => typeof e[1] === "string" && e[1].trim() !== "");
  const named = meaningful.map((key) => strings.find(([k]) => k === key)).find(Boolean);
  if (named ?? strings[0]) return firstLine((named ?? strings[0])![1]);
  for (const value of Object.values(args)) {
    if (value && typeof value === "object") {
      const nested = mainArgument(value as Record<string, unknown>);
      if (nested) return nested;
    }
  }
  const scalar = Object.entries(args).find(([, v]) => typeof v === "number" || typeof v === "boolean");
  return scalar ? `${scalar[0]} ${String(scalar[1])}` : "";
}

export interface DiffLine {
  mark: " " | "-" | "+";
  text: string;
}

const lines = (text: string) => (text ? text.replace(/\n$/, "").split("\n") : []);

// Common ends are trimmed, then the middle is matched; a middle too large to
// match is shown as replaced whole.
export function diffLines(before: string, after: string): DiffLine[] {
  const a = lines(before);
  const b = lines(after);
  let head = 0;
  while (head < a.length && head < b.length && a[head] === b[head]) head++;
  let tail = 0;
  while (tail < a.length - head && tail < b.length - head && a[a.length - 1 - tail] === b[b.length - 1 - tail]) tail++;
  const x = a.slice(head, a.length - tail);
  const y = b.slice(head, b.length - tail);
  const same = (text: string): DiffLine => ({ mark: " ", text });
  const removed = (text: string): DiffLine => ({ mark: "-", text });
  const added = (text: string): DiffLine => ({ mark: "+", text });
  let middle: DiffLine[];
  if (x.length * y.length > 1_000_000) middle = [...x.map(removed), ...y.map(added)];
  else {
    // Longest common subsequence of what remains, filled from the end.
    const w = y.length + 1;
    const table = new Uint32Array((x.length + 1) * w);
    for (let i = x.length - 1; i >= 0; i--)
      for (let j = y.length - 1; j >= 0; j--)
        table[i * w + j] = x[i] === y[j] ? table[(i + 1) * w + j + 1] + 1 : Math.max(table[(i + 1) * w + j], table[i * w + j + 1]);
    middle = [];
    let i = 0;
    let j = 0;
    while (i < x.length || j < y.length) {
      if (i < x.length && j < y.length && x[i] === y[j]) {
        middle.push(same(x[i]));
        i++;
        j++;
      } else if (i < x.length && (j >= y.length || table[(i + 1) * w + j] >= table[i * w + j + 1])) middle.push(removed(x[i++]));
      else middle.push(added(y[j++]));
    }
  }
  return [...a.slice(0, head).map(same), ...middle, ...a.slice(a.length - tail).map(same)];
}

export function describeTool(name: string, args: string): ToolLine {
  const a = parseArgs(args);
  const text = (key: string) => (typeof a[key] === "string" ? (a[key] as string) : "");
  switch (name) {
    case "bash":
      return { kind: "command", verb: "run", target: firstLine(text("command")) };
    case "read":
      return { kind: "read", verb: "read", target: text("path") };
    case "edit": {
      const diff = diffLines(text("old_string"), text("new_string"));
      return {
        kind: "edit",
        verb: "edit",
        target: text("path"),
        added: diff.filter((l) => l.mark === "+").length,
        removed: diff.filter((l) => l.mark === "-").length,
      };
    }
    case "write":
      return { kind: "write", verb: "write", target: text("path"), added: lines(text("content")).length, removed: 0 };
    case "grep":
      return { kind: "search", verb: "grep", target: [text("pattern"), text("path") && `in ${text("path")}`].filter(Boolean).join(" ") };
    case "glob":
      return { kind: "search", verb: "glob", target: text("pattern") };
    case "list":
      return { kind: "read", verb: "list", target: text("path") || "." };
    case "websearch":
      return { kind: "search", verb: "search web", target: text("query") };
    default:
      if (name.startsWith("delegate_")) {
        return { kind: "agent", verb: "delegate", target: [text("agent_name"), firstLine(text("task"))].filter(Boolean).join(": ") };
      }
      return { kind: "call", verb: toolName(name), target: mainArgument(a) };
  }
}

const phrases: [ToolKind, string, string, string][] = [
  ["command", "ran", "command", "commands"],
  ["edit", "edited", "file", "files"],
  ["write", "wrote", "file", "files"],
  ["read", "read", "file", "files"],
  ["search", "made", "search", "searches"],
  ["agent", "delegated", "task", "tasks"],
  ["call", "called", "tool", "tools"],
];

// A run of calls in plain words. A denied call never ran, so it is only
// counted as denied.
export function summarise(tools: ToolItem[]) {
  const counted = new Map<ToolKind, Set<string>>();
  let added = 0;
  let removed = 0;
  for (const tool of tools) {
    if (tool.status === "denied") continue;
    const line = describeTool(tool.name, tool.args);
    const set = counted.get(line.kind) ?? new Set<string>();
    counted.set(line.kind, set);
    // Files are counted once however often they were touched.
    const byPath = line.kind === "edit" || line.kind === "write" || line.kind === "read";
    set.add(byPath && line.target ? line.target : `#${tool.id}`);
    if (tool.status !== "error") {
      added += line.added ?? 0;
      removed += line.removed ?? 0;
    }
  }
  const text = phrases
    .flatMap(([kind, verb, one, many]) => {
      const n = counted.get(kind)?.size;
      return n ? [`${verb} ${n} ${n === 1 ? one : many}`] : [];
    })
    .join(" · ");
  return {
    text,
    added,
    removed,
    failed: tools.filter((t) => t.status === "error").length,
    denied: tools.filter((t) => t.status === "denied").length,
    running: tools.filter((t) => !t.status).length,
  };
}

// The question an approval asks, in words.
export function approvalTitle(name: string): string {
  if (name === "bash") return "Run this command?";
  if (name === "edit") return "Change this file?";
  if (name === "write") return "Write this file?";
  if (name.startsWith("delegate_")) return "Hand this task to an agent?";
  return `Use ${toolName(name)}?`;
}
