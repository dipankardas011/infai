// Turns the join-stream (one snapshot, then live events) into what is drawn.
// Untouched items keep their identity so memoized rows skip rendering.
import { displayUserText } from "./text.ts";
import { outcome } from "./toolOutput.ts";
import type {
  Approval,
  Artifact,
  ChatImage,
  ChatMessage,
  ChildStatus,
  Elicitation,
  LearningJob,
  McpPrompt,
  McpResource,
  McpStatus,
  MemoryRecall,
  SessionStatus,
  SessionView,
  StreamEvent,
  Task,
  TokenUsage,
  ToolStatus,
} from "./types.ts";

type ItemBody =
  | { kind: "user"; text: string; images: number; attached?: ChatImage[]; recall?: MemoryRecall }
  | { kind: "assistant" | "reasoning"; text: string; open: boolean }
  | { kind: "tool"; callId: string; name: string; args: string; status?: ToolStatus; output?: string }
  | { kind: "artifacts"; artifacts: Artifact[] }
  | { kind: "learning"; job: LearningJob }
  | { kind: "notice"; level: "info" | "error"; text: string };

export type Item = ItemBody & { id: number };

export interface Pending {
  clientMessageId: string;
  text: string;
}

export interface Timeline {
  items: Item[];
  nextId: number;
  status: SessionStatus;
  approval: Approval | null;
  elicitation: Elicitation | null;
  children: ChildStatus[];
  // Sent but not yet echoed back by the agent loop, which may be mid-turn.
  pending: Pending[];
  checklist: Task[];
  usage: TokenUsage | null;
  policy: string;
  policies: string[];
  prompts: McpPrompt[];
  resources: McpResource[];
  mcp: McpStatus[];
  // Calls whose result is not a transcript row: skill loads and the checklist.
  hidden: string[];
}

export const emptyTimeline: Timeline = {
  items: [],
  nextId: 1,
  status: "idle",
  approval: null,
  elicitation: null,
  children: [],
  pending: [],
  checklist: [],
  usage: null,
  policy: "",
  policies: [],
  prompts: [],
  resources: [],
  mcp: [],
  hidden: [],
};

// contracts.AcceptanceScriptPrefix: feedback meant for the model, not the reader.
const evalFeedbackPrefix = "[acceptance_script failure] ";

// session.continuationContext: what a compacted history starts with, sent in the
// user's name. The checklist after it is shown from the view.
const continuation = /^<context-summary>\n([\s\S]*)\n<\/context-summary>/;

export function isRunning(status: SessionStatus): boolean {
  return status === "busy" || status === "waiting_approval" || status === "compacting";
}

function closeLast(items: Item[]): Item[] {
  const last = items[items.length - 1];
  if (!last || !("open" in last) || !last.open) return items;
  return [...items.slice(0, -1), { ...last, open: false }];
}

function push(state: Timeline, body: ItemBody): Timeline {
  const item = { ...body, id: state.nextId } as Item;
  return { ...state, items: [...closeLast(state.items), item], nextId: state.nextId + 1 };
}

function notice(state: Timeline, text: string, level: "info" | "error" = "info"): Timeline {
  return push(state, { kind: "notice", level, text });
}

function delta(state: Timeline, kind: "assistant" | "reasoning", text: string): Timeline {
  const last = state.items[state.items.length - 1];
  if (last?.kind === kind && last.open) {
    const items = state.items.slice();
    items[items.length - 1] = { ...last, text: last.text + text };
    return { ...state, items };
  }
  return push(state, { kind, text, open: true });
}

// Providers may reuse call ids across turns, so the newest unanswered call wins.
function finishTool(state: Timeline, callId: string, name: string, status: ToolStatus, output: string): Timeline {
  for (let i = state.items.length - 1; i >= 0; i--) {
    const item = state.items[i];
    if (item.kind === "tool" && item.callId === callId && !item.status) {
      const items = closeLast(state.items).slice();
      items[i] = { ...item, status: outcome(item.name, status, output), output };
      return { ...state, items };
    }
  }
  return push(state, { kind: "tool", callId, name, args: "", status: outcome(name, status, output), output });
}

// Only an object that is exactly a checklist counts, as in the TUI.
function checklistFrom(output: string): Task[] | null {
  try {
    const value = JSON.parse(output);
    const keys = Object.keys(value);
    if (keys.length === 1 && keys[0] === "items") return value.items ?? [];
  } catch {
    // A failed call reports text, not a state.
  }
  return null;
}

function toolCall(state: Timeline, callId: string, name: string, args: string): Timeline {
  if (name === "read_skill" || name === "task_checklist") {
    const next = { ...state, hidden: [...state.hidden, callId] };
    if (name !== "read_skill") return { ...next, items: closeLast(next.items) };
    let skill = name;
    try {
      skill = JSON.parse(args).name || name;
    } catch {
      // Arguments still arriving or malformed: name the tool instead.
    }
    return notice(next, `Skill loaded: ${skill}`);
  }
  const hidden = state.hidden.includes(callId) ? state.hidden.filter((id) => id !== callId) : state.hidden;
  return push({ ...state, hidden }, { kind: "tool", callId, name, args });
}

function userMessage(
  state: Timeline,
  text: string,
  images: number,
  recall?: MemoryRecall,
  attached?: ChatImage[],
): Timeline {
  if (text.startsWith(evalFeedbackPrefix)) return state;
  const summary = continuation.exec(text)?.[1];
  if (summary !== undefined) return notice(state, `Context compacted\n\n${summary}`);
  return push(state, { kind: "user", text: displayUserText(text), images, recall, attached });
}

function dropPending(state: Timeline, clientMessageId: string | undefined): Timeline {
  if (!clientMessageId || !state.pending.some((p) => p.clientMessageId === clientMessageId)) return state;
  return { ...state, pending: state.pending.filter((p) => p.clientMessageId !== clientMessageId) };
}

function evaluation(state: Timeline, result: { passed: boolean; output?: string }): Timeline {
  return result.passed
    ? notice(state, "Acceptance script passed")
    : notice(state, `Acceptance script failed\n${result.output ?? ""}`, "error");
}

export function applyEvent(state: Timeline, event: StreamEvent): Timeline {
  const content = event.content ?? "";
  const result = event.tool_result;
  // Skill loads and checklist updates report their tool result under their own kind.
  if (result) {
    if (event.delta_kind === "skill_load" || result.CallName === "read_skill") return state;
    if (event.delta_kind === "task_checklist_result" || result.CallName === "task_checklist") {
      const tasks = result.Status === "success" ? checklistFrom(result.Output) : null;
      return tasks ? { ...state, checklist: tasks } : state;
    }
    return finishTool(state, result.CallID, result.CallName, result.Status, result.Error || result.Output);
  }
  switch (event.delta_kind) {
    case "content":
      return content ? delta(state, "assistant", content) : state;
    case "reasoning":
      return content ? delta(state, "reasoning", content) : state;
    case "message_from_agent_inbox": {
      const next = dropPending(state, event.client_message_id);
      if (event.project_brief_update) return notice(next, `Project brief updated (rev ${event.project_brief_update.revision})`);
      if (event.learning_job) return push(next, { kind: "learning", job: event.learning_job });
      return userMessage(next, content, event.attachments?.image_count ?? 0, event.memory_recall);
    }
    case "tool_call": {
      const call = event.tool_call;
      if (!call) return state;
      return toolCall(state, call.id, call.function.name, call.function.arguments);
    }
    case "session_transition_state": {
      const status = content as SessionStatus;
      const items = closeLast(state.items);
      return { ...state, items, status };
    }
    case "agent_usage":
      try {
        return { ...state, usage: JSON.parse(content) as TokenUsage };
      } catch {
        return state;
      }
    case "hitl_policy_changed":
      if (!content || content === state.policy) return state;
      return { ...state, policy: content };
    case "approval_requested":
      return { ...state, approval: event.hitl_call ?? null };
    case "approval_resolved":
      return state.approval?.id === event.hitl_result?.req_id ? { ...state, approval: null } : state;
    case "elicitation_requested": {
      const request = event.elicitation;
      if (!request) return state;
      return { ...notice(state, `${request.server} asks: ${request.message}`), elicitation: request };
    }
    case "elicitation_resolved": {
      const answer = event.elicitation_result;
      const values = Object.entries(answer?.content ?? {}).map(([k, v]) => `${k}=${String(v)}`);
      const next = answer
        ? notice(state, `Elicitation: ${answer.action}${values.length ? ` (${values.join(", ")})` : ""}`)
        : state;
      return next.elicitation?.id === answer?.req_id ? { ...next, elicitation: null } : next;
    }
    case "provider_event":
    case "subscriber_gap":
      return content ? notice(state, content, "error") : state;
    case "session_fatal":
      return { ...notice(state, content, "error"), status: "tombstone", approval: null, elicitation: null };
    case "session_manual_compaction":
    case "session_auto_compaction":
      return notice(state, "Compacting context…");
    case "compaction_executed":
      if (event.compaction?.err) return notice(state, `Compaction failed: ${event.compaction.err}`, "error");
      return { ...notice(state, `Context compacted\n\n${event.compaction?.summary ?? ""}`), usage: null };
    case "eval_result":
      return event.eval ? evaluation(state, event.eval) : state;
    case "artifact":
      return event.artifacts?.length ? push(state, { kind: "artifacts", artifacts: event.artifacts }) : state;
    case "child_status": {
      const child = event.sidecar;
      if (!child) return state;
      return { ...state, children: [...state.children.filter((c) => c.id !== child.id), child] };
    }
    default:
      return state;
  }
}

function applyMessage(state: Timeline, message: ChatMessage): Timeline {
  const text = message.content ?? "";
  switch (message.role) {
    case "user": {
      const next = dropPending(state, message.client_message_id);
      if (message.project_brief_update) {
        return notice(next, `Project brief updated (rev ${message.project_brief_update.revision})`);
      }
      if (message.learning_job) return push(next, { kind: "learning", job: message.learning_job });
      return userMessage(next, text, message.images?.length ?? 0, message.memory_recall, message.images);
    }
    case "assistant": {
      let next = state;
      if (message.reasoning_content) next = push(next, { kind: "reasoning", text: message.reasoning_content, open: false });
      if (text) next = push(next, { kind: "assistant", text, open: false });
      if (message.artifacts?.length) next = push(next, { kind: "artifacts", artifacts: message.artifacts });
      if (message.eval) next = evaluation(next, message.eval);
      for (const call of message.tool_calls ?? []) {
        next = toolCall(next, call.id, call.function.name, call.function.arguments);
      }
      return next;
    }
    case "tool": {
      const callId = message.tool_call_id ?? "";
      if (state.hidden.includes(callId)) {
        const tasks = checklistFrom(text);
        return tasks ? { ...state, checklist: tasks } : state;
      }
      return finishTool(state, callId, "tool", message.status || "success", text);
    }
    default:
      return state;
  }
}

// A snapshot replaces everything but the prompts still waiting for their echo.
export function fromView(view: SessionView, pending: Pending[]): Timeline {
  let state: Timeline = { ...emptyTimeline, pending, usage: view.meta.last_turn_meta?.usage ?? null };
  for (const message of view.history ?? []) state = applyMessage(state, message);
  for (const event of view.in_flight ?? []) state = applyEvent(state, event);
  // The replayed log may hold requests that were since answered.
  return {
    ...state,
    status: view.status,
    approval: view.pending_approval ?? null,
    elicitation: view.pending_elicitation ?? null,
    checklist: view.checklist ? (view.checklist.items ?? []) : state.checklist,
    policy: view.active_policy ?? "",
    policies: view.available_policies ?? [],
    prompts: view.prompts ?? [],
    resources: view.resources ?? [],
    mcp: view.mcp ?? [],
  };
}

export type Action =
  | { type: "view"; view: SessionView }
  | { type: "events"; events: StreamEvent[] }
  | { type: "sent"; prompt: Pending }
  | { type: "unsent"; clientMessageId: string }
  | { type: "policy"; policy: string; policies: string[] };

export function reduce(state: Timeline, action: Action): Timeline {
  switch (action.type) {
    case "view":
      return fromView(action.view, state.pending);
    case "events":
      return action.events.reduce(applyEvent, state);
    case "sent":
      return { ...state, pending: [...state.pending, action.prompt] };
    case "unsent":
      return dropPending(state, action.clientMessageId);
    case "policy":
      return { ...state, policy: action.policy, policies: action.policies };
  }
}
