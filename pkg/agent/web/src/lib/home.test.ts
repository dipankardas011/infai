import { describe, expect, it } from "vitest";
import { ago, commonFolder, dayOf, defaultProject, deskSlips, filterGroups, groupSessions, isConcluded, nameFrom, newProject, recentFolders, statusOf } from "./home";
import { nilId } from "./text";
import type { SessionSummary } from "./types";

const session = (id: string, more: Partial<SessionSummary> = {}): SessionSummary => ({
  id,
  name: id,
  provider: "p",
  model: "m",
  cwd: `/ws/${id}`,
  updated_at: "2027-01-02T00:00:00Z",
  active: false,
  ...more,
});
const projects = [
  { id: "1", name: "infai" },
  { id: "2", name: "eksctl" },
];
const sessions = [
  session("ingress", { project_id: "2", parent_id: nilId, model: "large" }),
  session("fonts", { project_id: "1", active: true, status: "busy" }),
  session("check", { parent_id: "fonts", agent_kind: "sidecar_loop", active: true, status: "waiting_approval" }),
  session("learn", { parent_id: "check", agent_kind: "experience_loop" }),
  session("notes", { project_id: "1" }),
];
const groups = groupSessions(sessions, projects);
const names = (found: typeof groups) => found.map((g) => [g.name, g.rows.map((r) => r.session.id)]);

describe("home list", () => {
  it("groups top-level sessions by project, newest first, with agents nested", () => {
    expect(names(groups)).toEqual([
      ["eksctl", ["ingress"]],
      ["infai", ["fonts", "notes"]],
    ]);
    expect(groups[1].rows[0].agents.map((a) => [a.session.id, a.depth])).toEqual([
      ["check", 1],
      ["learn", 2],
    ]);
  });

  it("searches name, project, folder and model", () => {
    for (const [query, id] of [
      ["notes", "notes"],
      ["EKSCTL", "ingress"],
      ["/ws/fonts", "fonts"],
      ["large", "ingress"],
    ]) {
      expect(filterGroups(groups, query, "all").flatMap((g) => g.rows.map((r) => r.session.id))).toEqual([id]);
    }
    expect(filterGroups(groups, "nothing", "all")).toEqual([]);
  });

  it("lists a caller whose agent matches, and reveals the agent", () => {
    const needs = filterGroups(groups, "", "needs");
    expect(names(needs)).toEqual([["infai", ["fonts"]]]);
    expect(needs[0].rows[0].reveal).toBe(true);
    expect(filterGroups(groups, "", "working")[0].rows[0].reveal).toBeUndefined();
    // The closed learning agent does not make its open caller closed.
    expect(names(filterGroups(groups, "", "closed"))).toEqual([
      ["eksctl", ["ingress"]],
      ["infai", ["notes"]],
    ]);
  });

  it("counts a merely closed session as one that can still take work", () => {
    expect(isConcluded(session("closed", { status: "tombstone" }))).toBe(false);
    expect(isConcluded(session("ended", { status: "completed", conclusion: { status: "completed" } }))).toBe(true);
    expect(isConcluded(session("live", { active: true, status: "max_iteration_exhausted" }))).toBe(true);
  });

  it("names a new session after the first line of its work", () => {
    expect(nameFrom("  Fix the fonts \nthen ship")).toBe("Fix the fonts");
    expect(Array.from(nameFrom("\u{1F600}".repeat(80)))).toHaveLength(70);
  });

  it("words status and age", () => {
    expect(statusOf(sessions[0])).toBe("closed");
    expect(statusOf(sessions[1])).toBe("busy");
    expect(statusOf(session("gone", { status: "tombstone" }))).toBe("closed");
    expect(statusOf(session("ended", { status: "tombstone", conclusion: { status: "completed" } }))).toBe("completed");
    const from = "2027-01-01T00:00:00Z";
    const after = (minutes: number) => ago(from, Date.parse(from) + minutes * 60_000);
    expect([0, 2, 90, 3 * 1440].map(after)).toEqual(["now", "2m", "1h", "3d"]);
  });

  it("defaults the project and suggests folders", () => {
    expect(defaultProject("/ws/ingress", projects, sessions)).toBe("2");
    expect(defaultProject("/elsewhere/infai", projects, sessions)).toBe("1");
    expect(defaultProject("/elsewhere/new", projects, sessions)).toBe(newProject);
    expect(recentFolders(sessions)).toEqual(["/ws/ingress", "/ws/fonts", "/ws/notes"]);
  });
});

describe("home desk and ledger", () => {
  it("puts what waits on the reader first, then what is open", () => {
    const list = groupSessions(
      [
        session("new", { updated_at: "2027-01-02T00:00:00Z" }),
        session("open", { active: true, status: "idle", updated_at: "2027-01-01T00:00:00Z" }),
        session("caller", { updated_at: "2026-12-01T00:00:00Z" }),
        session("agent", { parent_id: "caller", agent_kind: "sidecar_loop", active: true, status: "waiting_approval" }),
      ],
      [],
    );
    const slips = deskSlips(list);
    expect(slips.map((s) => s.row.session.id)).toEqual(["caller", "open", "new"]);
    expect(slips[0].need?.id).toBe("agent");
  });

  it("dates rows by the calendar", () => {
    const now = new Date(2027, 0, 8, 10).getTime();
    const at = (day: number, hour: number) => new Date(2027, 0, day, hour).toISOString();
    expect([at(8, 0), at(7, 23), at(2, 0), at(1, 23)].map((t) => dayOf(t, now))).toEqual(["Today", "This week", "This week", "Earlier"]);
  });

  it("finds the folder a project mostly works in", () => {
    const row = (cwd: string) => ({ session: session(cwd, { cwd }), agents: [] });
    expect(commonFolder([row("/a"), row("/b"), row("/b")])).toBe("/b");
  });
});
