// What the home page shows, kept apart from how it draws it.
import { nilId } from "./text.ts";
import type { Project, SessionSummary } from "./types.ts";

export const label = (s: { id: string; name?: string }) => s.name || s.id.slice(-8);

export const isChild = (s: SessionSummary) => s.agent_kind === "sidecar_loop" || s.agent_kind === "experience_loop";

// The server lists any session it is not holding as a tombstone, so for those
// only a recorded conclusion says that it has ended.
export function isConcluded(s: SessionSummary) {
  const status = s.active ? s.status : s.conclusion?.status;
  return status === "completed" || status === "max_iteration_exhausted" || status === "tombstone";
}

const isWorking = (s: SessionSummary) => s.status === "busy" || s.status === "compacting";

export function statusOf(s: SessionSummary): { mark: string; text: string; tone: string } {
  if (s.status === "waiting_approval") return { mark: "◆", text: "needs you", tone: "need" };
  if (isWorking(s)) return { mark: "●", text: s.status === "busy" ? "working" : "compacting", tone: "run" };
  if (!s.active) return { mark: "○", text: "closed", tone: "" };
  return { mark: "●", text: (s.status ?? "idle").replaceAll("_", " "), tone: "" };
}

export function ago(time: string, now: number) {
  const minutes = Math.max(0, Math.floor((now - Date.parse(time)) / 60_000));
  if (minutes < 1) return "now";
  if (minutes < 60) return `${minutes}m`;
  if (minutes < 1440) return `${Math.floor(minutes / 60)}h`;
  return `${Math.floor(minutes / 1440)}d`;
}

// The server requires a name of at most contracts.MaxNameLength characters.
export const nameFrom = (work: string) => Array.from(work.trim().split("\n")[0].trim()).slice(0, 70).join("");

export const newProject = "new";

export const folderName = (path: string) => path.split("/").filter(Boolean).pop() ?? "root";

// The TUI's choice: the project last used in this folder, else the one named
// after it, else a new one.
export function defaultProject(cwd: string, projects: Project[], sessions: SessionSummary[]) {
  const recent = sessions.find((s) => s.cwd === cwd && projects.some((p) => p.id === s.project_id));
  if (recent) return recent.project_id!;
  return projects.find((p) => p.name.toLowerCase() === folderName(cwd).toLowerCase())?.id ?? newProject;
}

export const recentFolders = (sessions: SessionSummary[]) =>
  [...new Set(sessions.flatMap((s) => (s.cwd && !isChild(s) ? [s.cwd] : [])))].slice(0, 10);

export interface Agent {
  session: SessionSummary;
  depth: number;
}

export interface Row {
  session: SessionSummary;
  agents: Agent[];
  // Listed only because one of its agents matched, so that agent must show.
  reveal?: boolean;
}

export interface Group {
  key: string;
  projectId?: string;
  name: string;
  rows: Row[];
}

// Top-level sessions under their project, each holding the agents it started.
// Sessions arrive newest first, so groups do too.
export function groupSessions(sessions: SessionSummary[], projects: Project[]): Group[] {
  const known = new Set(sessions.map((s) => s.id));
  const byParent = new Map<string, SessionSummary[]>();
  for (const s of sessions) {
    const parent = s.parent_id && known.has(s.parent_id) ? s.parent_id : nilId;
    byParent.set(parent, [...(byParent.get(parent) ?? []), s]);
  }
  const groups = new Map<string, Group>();
  for (const root of byParent.get(nilId) ?? []) {
    const project = projects.find((p) => p.id === root.project_id);
    const key = project?.id ?? "none";
    const group = groups.get(key) ?? { key, projectId: project?.id, name: project?.name ?? "No project", rows: [] };
    groups.set(key, group);
    const agents: Agent[] = [];
    const add = (parent: string, depth: number) => {
      for (const session of byParent.get(parent) ?? []) {
        agents.push({ session, depth });
        add(session.id, depth + 1);
      }
    };
    add(root.id, 1);
    group.rows.push({ session: root, agents });
  }
  return [...groups.values()];
}

export type Filter = "all" | "needs" | "working" | "closed";

const passes: Record<Filter, (s: SessionSummary) => boolean> = {
  all: () => true,
  needs: (s) => s.status === "waiting_approval",
  working: isWorking,
  closed: (s) => !s.active,
};

export function filterGroups(groups: Group[], query: string, filter: Filter): Group[] {
  const needle = query.toLowerCase().trim();
  if (!needle && filter === "all") return groups;
  return groups.flatMap((group) => {
    const matches = (s: SessionSummary) =>
      passes[filter](s) && `${label(s)} ${group.name} ${s.cwd} ${s.provider}/${s.model}`.toLowerCase().includes(needle);
    const rows = group.rows.flatMap((row) => {
      if (matches(row.session)) return [row];
      // A finished agent does not make its open caller a closed session.
      const hit = filter !== "closed" && row.agents.some((a) => matches(a.session));
      return hit ? [{ ...row, reveal: true }] : [];
    });
    return rows.length ? [{ ...group, rows }] : [];
  });
}

export type Day = "Today" | "This week" | "Earlier";

// By the reader's calendar: "this week" is the six days before today.
export function dayOf(time: string, now: number): Day {
  const midnight = new Date(now).setHours(0, 0, 0, 0);
  const at = Date.parse(time);
  return at >= midnight ? "Today" : at >= midnight - 6 * 86_400_000 ? "This week" : "Earlier";
}

// The folder most of a project's sessions work in; rows name only the others.
export function commonFolder(rows: Row[]): string {
  const counts = new Map<string, number>();
  for (const { session } of rows) if (session.cwd) counts.set(session.cwd, (counts.get(session.cwd) ?? 0) + 1);
  return [...counts].sort((a, b) => b[1] - a[1])[0]?.[0] ?? "";
}

export interface Slip {
  row: Row;
  project: string;
  // The session in this tree that waits for an approval or is at work.
  need?: SessionSummary;
  work?: SessionSummary;
  open: boolean;
}

// What lies on the desk: whatever waits for the reader, then what is open, then
// the latest.
export function deskSlips(groups: Group[], count = 4): Slip[] {
  const rank = (s: Slip) => (s.need ? 0 : s.open ? 1 : 2);
  return groups
    .flatMap((group) =>
      group.rows.map((row) => {
        const tree = [row.session, ...row.agents.map((a) => a.session)];
        return {
          row,
          project: group.name,
          need: tree.find((s) => s.status === "waiting_approval"),
          work: tree.find(isWorking),
          open: tree.some((s) => s.active),
        };
      }),
    )
    .sort((a, b) => rank(a) - rank(b) || b.row.session.updated_at.localeCompare(a.row.session.updated_at))
    .slice(0, count);
}
