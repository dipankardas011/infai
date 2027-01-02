// The timeline as a transit map: which events become stops, and which row and
// lane each takes. One stop per row, so no two labels can ever meet.
import { displayUserText, nilId, oneLine } from "./text.ts";
import type { TimelineEvent, TimelineView } from "./types.ts";

export type Gate = "pass" | "fail";
export type StopKind = "station" | "run" | "sidecar" | "compaction";

export interface Stop {
  // The first event of the stop; `last` is the one to branch from.
  id: string;
  last: string;
  kind: StopKind;
  parent?: string;
  row: number;
  lane: number;
  // On the way from the start to the current head.
  onMain: boolean;
  head: boolean;
  // The notebook's request number along this path.
  n?: number;
  title: string;
  text: string;
  gate?: Gate;
  gateText?: string;
  // A child session, only when the record names it.
  child?: { id: string; name: string; status: string };
  // How many requests the notebook shows after this one; absent when the
  // notebook does not show it (another branch, or before a compaction).
  fromEnd?: number;
}

// A side line: leaves at one stop's row and returns at another's.
export interface Spur {
  from: string;
  to?: string;
  lane: number;
  fromRow: number;
  toRow: number;
  gate?: Gate;
}

export interface LineMap {
  stops: Stop[];
  spurs: Spur[];
  lanes: number;
}

interface Answer {
  id: string;
  name: string;
  status: string;
  gate?: Gate;
  body: string;
}

const uuid = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}";
// delegate.childAnswerText and delegate.ChildAttribution
const answerHeader = new RegExp(`^\\[sidecar_loop (?:(.*) \\((${uuid})\\)|(${uuid})) (\\w+)\\]`);
// The tool result of a background delegation.
const startedLine = new RegExp(`^sidecar agent "(.*)" \\((${uuid})\\) started`);

export function sidecarAnswer(text: string): Answer | undefined {
  const head = answerHeader.exec(text);
  if (!head) return;
  const [, name, named, bare, status] = head;
  const rest = text.slice(head[0].length).trim();
  // contracts.AcceptanceScriptPrefix
  const gate = /^\[acceptance_script (success|failure)\]/.exec(rest);
  return {
    id: named ?? bare,
    name: name ?? "sidecar",
    status,
    gate: gate ? (gate[1] === "success" ? "pass" : "fail") : undefined,
    body: gate ? rest.slice(gate[0].length).trim() : rest,
  };
}

interface Step {
  event: TimelineEvent;
  kind: StopKind | "step";
  // Counted by the notebook as a request, even when not drawn as a station.
  counted: boolean;
  text: string;
  calls: string[];
  answer?: Answer;
  // Whether the answer's child link can be trusted.
  linked?: boolean;
  started?: string;
  gate?: Gate;
  gateText?: string;
}

function read(event: TimelineEvent, callNames: Map<string, string>): Step {
  const { record, preview } = event;
  const message = record?.message;
  const step: Step = { event, kind: "step", counted: false, text: "", calls: [] };
  if (event.kind === "compaction" || record?.compaction) {
    const text = record?.compaction?.summary ?? preview?.text?.replace(/^context compacted: /, "") ?? "";
    return { ...step, kind: "compaction", counted: true, text };
  }
  if (event.kind === "sidecar_loop") {
    const text = record?.text ?? preview?.text ?? "";
    const answer = sidecarAnswer(text);
    return { ...step, kind: "sidecar", text: answer?.body ?? text, answer, linked: !!answer && !!record };
  }
  const role = message?.role ?? preview?.role;
  const text = message?.content ?? preview?.text ?? "";
  if (message?.eval) {
    step.gate = message.eval.passed ? "pass" : "fail";
    step.gateText = message.eval.output;
  }
  if (role === "user") {
    if (message?.project_brief_update || message?.learning_job || text.startsWith("[acceptance_script failure] ")) return step;
    // A background answer is a user message signed with the child's name.
    const answer = !message || message.name?.endsWith(")") ? sidecarAnswer(text) : undefined;
    if (answer) return { ...step, kind: "sidecar", text: answer.body, answer, linked: !!message };
    const images = message?.images?.length ?? preview?.image_count ?? 0;
    return { ...step, kind: "station", counted: true, text: [displayUserText(text), images ? `[${images} image(s)]` : ""].filter(Boolean).join(" ") };
  }
  if (role === "tool") {
    const call = callNames.get(message?.tool_call_id ?? "") ?? "";
    // Only a delegation's own result may speak for a child session.
    if (/^delegate_.*sidecar/.test(call)) {
      const started = startedLine.exec(text)?.[2];
      if (started) return { ...step, started };
      const answer = sidecarAnswer(text);
      if (answer) return { ...step, kind: "sidecar", text: answer.body, answer, linked: true };
    }
    return { ...step, text: "" };
  }
  return { ...step, text, calls: message?.tool_calls?.map((c) => c.function.name) ?? [] };
}

// Markdown marks are noise in a one-line excerpt.
const plain = (text: string) => text.replace(/^\s{0,3}(#{1,6}|>|[-*+]) /gm, "").replace(/\*\*|__|`/g, "");

function runTitle(steps: Step[]): { title: string; text: string } {
  const calls = steps.flatMap((s) => s.calls);
  const replies = steps.filter((s) => s.event.record?.message?.role !== "tool" && s.text);
  const said = replies.at(-1)?.text ?? "";
  const images = steps.reduce((n, s) => n + (s.event.record?.message?.artifacts?.length ?? s.event.preview?.artifact_count ?? 0), 0);
  const counts = [
    calls.length && `${calls.length} ${calls.length === 1 ? "call" : "calls"}`,
    replies.length && `${replies.length} ${replies.length === 1 ? "reply" : "replies"}`,
    images && `${images} generated ${images === 1 ? "image" : "images"}`,
  ].filter(Boolean);
  const title = counts.join(" · ") || `${steps.length} ${steps.length === 1 ? "step" : "steps"}`;
  const names = [...new Set(calls)].join(", ");
  return { title, text: plain(said) || names };
}

export function buildMap(view: TimelineView): LineMap {
  const events = [...view.events].sort((a, b) => (a.id < b.id ? -1 : 1));
  const byId = new Map(events.map((e) => [e.id, e]));
  const callNames = new Map<string, string>();
  const children = new Map<string, TimelineEvent[]>();
  for (const event of events) {
    for (const call of event.record?.message?.tool_calls ?? []) callNames.set(call.id, call.function.name);
    const parent = byId.has(event.parent_id) ? event.parent_id : nilId;
    const list = children.get(parent);
    if (list) list.push(event);
    else children.set(parent, [event]);
  }
  const steps = new Map(events.map((e) => [e.id, read(e, callNames)]));

  const main = new Set<string>();
  for (let id = view.head; byId.has(id) && !main.has(id); id = byId.get(id)!.parent_id) main.add(id);

  // Fold chains of steps into one stop. Parents come before children.
  const groups: Step[][] = [];
  const groupOf = new Map<string, number>();
  for (const event of events) {
    const step = steps.get(event.id)!;
    const parent = steps.get(event.parent_id);
    const joins =
      step.kind === "step" &&
      parent?.kind === "step" &&
      !parent.gate &&
      children.get(event.parent_id)!.length === 1 &&
      event.parent_id !== view.head;
    const at = joins ? groupOf.get(event.parent_id)! : groups.push([]) - 1;
    groups[at].push(step);
    groupOf.set(event.id, at);
  }

  const stops: Stop[] = groups.map((group, row) => {
    const first = group[0];
    const last = group[group.length - 1];
    const parentGroup = groupOf.get(first.event.parent_id);
    const kind: StopKind = first.kind === "step" ? "run" : first.kind;
    const answer = first.answer;
    const words =
      kind === "run"
        ? runTitle(group)
        : kind === "compaction"
          ? { title: "Context compacted", text: first.text }
          : kind === "sidecar"
            ? { title: answer ? `${answer.name} returned` : "Sidecar returned", text: first.text }
            : { title: oneLine(first.text, 140), text: first.text };
    const gated = group.findLast((s) => s.gate);
    return {
      id: first.event.id,
      last: last.event.id,
      kind,
      parent: parentGroup === undefined ? undefined : groups[parentGroup][0].event.id,
      row,
      lane: 0,
      onMain: main.has(first.event.id),
      head: group.some((s) => s.event.id === view.head),
      ...words,
      gate: answer?.gate ?? gated?.gate,
      gateText: gated?.gateText,
      child: answer && first.linked ? { id: answer.id, name: answer.name, status: answer.status } : undefined,
    };
  });
  const stopById = new Map(stops.map((s) => [s.id, s]));

  // Request numbers, as the notebook counts them: a compaction starts over.
  const numbers = new Map<string, number>();
  for (const stop of stops) {
    const step = steps.get(stop.id)!;
    const before = (stop.parent && numbers.get(stop.parent)) || 0;
    const n = stop.kind === "compaction" ? 1 : before + (step.counted ? 1 : 0);
    numbers.set(stop.id, n);
    if (stop.kind === "station") stop.n = n;
  }
  let after = 0;
  for (let i = stops.length - 1; i >= 0; i--) {
    const stop = stops[i];
    if (!stop.onMain) continue;
    if (stop.kind === "station") stop.fromEnd = after;
    // Nothing older than the last compaction is in the notebook.
    if (stop.kind === "compaction") break;
    if (steps.get(stop.id)!.counted) after++;
  }

  // Lanes. Lane 0 is the main line; a branch or side line takes the leftmost
  // lane that is free for all the rows it spans.
  const taken: [number, number][][] = [];
  const claim = (from: number, to: number) => {
    let lane = 1;
    while (taken[lane]?.some(([a, b]) => from <= b && to >= a)) lane++;
    (taken[lane] ??= []).push([from, to]);
    return lane;
  };
  const below = new Map<string, Stop[]>();
  for (const stop of stops) if (stop.parent) below.set(stop.parent, [...(below.get(stop.parent) ?? []), stop]);
  const onward = (stop: Stop) => {
    const next = below.get(stop.id) ?? [];
    return next.find((s) => s.onMain) ?? (stop.onMain ? undefined : next[0]);
  };
  const placed = new Set<string>();
  for (let stop = stops.find((s) => s.onMain && !s.parent); stop; stop = onward(stop)) placed.add(stop.id);
  for (const stop of stops) {
    if (placed.has(stop.id)) continue;
    const line: Stop[] = [];
    for (let s: Stop | undefined = stop; s && !placed.has(s.id); s = onward(s)) {
      line.push(s);
      placed.add(s.id);
    }
    const from = stop.parent ? stopById.get(stop.parent)!.row : stop.row;
    const lane = claim(from, line[line.length - 1].row);
    for (const s of line) s.lane = lane;
  }

  const starts = new Map<string, Stop>();
  for (const stop of stops) {
    for (const step of groups[stop.row]) if (step.started) starts.set(step.started, stop);
  }
  const spurs: Spur[] = [];
  const returned = new Set<string>();
  for (const stop of stops) {
    if (stop.kind !== "sidecar") continue;
    const answer = steps.get(stop.id)!.answer;
    const from = (answer && starts.get(answer.id)) || (stop.parent ? stopById.get(stop.parent) : undefined);
    if (answer) returned.add(answer.id);
    const fromRow = from?.row ?? stop.row;
    spurs.push({ from: from?.id ?? stop.id, to: stop.id, fromRow, toRow: stop.row, lane: claim(fromRow, stop.row), gate: stop.gate });
  }
  // A child that has not answered runs alongside to the end of its line.
  for (const [id, from] of starts) {
    if (returned.has(id)) continue;
    let end = from;
    for (let next = onward(end); next; next = onward(next)) end = next;
    const toRow = Math.max(end.row, from.row + 1);
    spurs.push({ from: from.id, fromRow: from.row, toRow, lane: claim(from.row, toRow) });
  }

  return { stops, spurs, lanes: Math.max(1, taken.length) };
}
