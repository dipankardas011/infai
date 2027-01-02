import { describe, expect, it } from "vitest";
import { emptyTimeline, fromView, reduce, type Timeline } from "./timeline";
import type { SessionView, StreamEvent, ToolCall } from "./types";

const call: ToolCall = { id: "call_0", function: { name: "bash", arguments: '{"command":"ls"}' } };
const approval = { id: "a1", session_id: "s", tool_call: call, fingerprint: "f" };
const status = (content: string): StreamEvent => ({ delta_kind: "session_transition_state", content });
const result = (Output: string): StreamEvent => ({
  delta_kind: "tool_result",
  tool_result: { Status: "success", CallID: "call_0", CallName: "bash", Output, Error: "" },
});
const run = (state: Timeline, ...events: StreamEvent[]) => reduce(state, { type: "events", events });
const view = (over: Partial<SessionView>): SessionView => ({
  meta: { id: "s", provider: "p", model: "m" },
  history: [],
  status: "idle",
  in_flight: [],
  ...over,
});

describe("timeline reducer", () => {
  it("builds a turn from stream events", () => {
    const sent = reduce(emptyTimeline, { type: "sent", prompt: { clientMessageId: "c1", text: "hi" } });
    const state = run(
      sent,
      status("busy"),
      { delta_kind: "message_from_agent_inbox", client_message_id: "c1", content: "hi" },
      { delta_kind: "reasoning", content: "thin" },
      { delta_kind: "reasoning", content: "king" },
      { delta_kind: "content", content: "Hel" },
      { delta_kind: "content", content: "lo" },
      { delta_kind: "tool_call", tool_call: call },
      result("a.txt"),
      status("idle"),
    );
    expect(state.pending).toEqual([]);
    expect(state.status).toBe("idle");
    expect(state.items).toMatchObject([
      { kind: "user", text: "hi" },
      { kind: "reasoning", text: "thinking", open: false },
      { kind: "assistant", text: "Hello", open: false },
      { kind: "tool", name: "bash", status: "success", output: "a.txt" },
    ]);
  });

  it("keeps untouched items identical while streaming", () => {
    const before = run(emptyTimeline, { delta_kind: "message_from_agent_inbox", content: "q" }, { delta_kind: "content", content: "a" });
    const after = run(before, { delta_kind: "content", content: "b" });
    expect(after.items[0]).toBe(before.items[0]);
    expect(after.items[1]).not.toBe(before.items[1]);
  });

  it("matches a reused call id to the unanswered call", () => {
    const toolCall: StreamEvent = { delta_kind: "tool_call", tool_call: call };
    const state = run(emptyTimeline, toolCall, result("first"), toolCall, result("second"));
    expect(state.items.map((i) => i.kind === "tool" && i.output)).toEqual(["first", "second"]);
  });

  it("tracks approvals", () => {
    const waiting = run(emptyTimeline, { delta_kind: "approval_requested", hitl_call: approval }, status("waiting_approval"));
    expect(waiting.approval?.id).toBe("a1");
    const resolved = run(waiting, { delta_kind: "approval_resolved", hitl_result: { req_id: "a1", decision: "deny" } });
    expect(resolved.approval).toBeNull();
  });

  it("tracks elicitations", () => {
    const asked = run(emptyTimeline, { delta_kind: "elicitation_requested", elicitation: { id: "e1", server: "srv", message: "name?" } });
    expect(asked.elicitation?.id).toBe("e1");
    const done = run(asked, { delta_kind: "elicitation_resolved", elicitation_result: { req_id: "e1", action: "decline" } });
    expect(done.elicitation).toBeNull();
  });

  it("rebuilds from a snapshot: history, then in-flight, with the snapshot's pending state winning", () => {
    const state = fromView(
      view({
        status: "busy",
        history: [
          { role: "user", content: "list", client_message_id: "c1" },
          { role: "assistant", reasoning_content: "r", tool_calls: [call] },
          { role: "tool", tool_call_id: "call_0", content: "a.txt", status: "success" },
        ],
        in_flight: [{ delta_kind: "approval_requested", hitl_call: approval }, { delta_kind: "content", content: "done" }],
      }),
      [{ clientMessageId: "c1", text: "list" }, { clientMessageId: "c2", text: "next" }],
    );
    expect(state.items.map((i) => i.kind)).toEqual(["user", "reasoning", "tool", "assistant"]);
    expect(state.status).toBe("busy");
    expect(state.approval).toBeNull();
    expect(state.pending.map((p) => p.clientMessageId)).toEqual(["c2"]);
  });
});

describe("a compacted history", () => {
  it("shows its summary as a notice, not as a request", () => {
    const content = '<context-summary>\n## Why\nShip it.\n</context-summary>\n\n<task_checklist source="harness">\n{}\n</task_checklist>';
    const state = fromView(view({ history: [{ role: "user", content }, { role: "user", content: "go on" }] }), []);
    expect(state.items).toMatchObject([
      { kind: "notice", text: "Context compacted\n\n## Why\nShip it." },
      { kind: "user", text: "go on" },
    ]);
  });

  it("leaves a request that only mentions the tag alone", () => {
    const state = fromView(view({ history: [{ role: "user", content: "why does <context-summary> show up?" }] }), []);
    expect(state.items).toMatchObject([{ kind: "user" }]);
  });
});

describe("timeline side state", () => {
  const named = (name: string, args: string): StreamEvent => ({ delta_kind: "tool_call", tool_call: { id: "t", function: { name, arguments: args } } });
  const checklist = '{"items":[{"title":"x","description":"","status":"pending"}]}';

  it("keeps checklist calls out of the transcript, live and from history", () => {
    const live = run(emptyTimeline, named("task_checklist", "{}"), {
      delta_kind: "task_checklist_result",
      tool_result: { Status: "success", CallID: "t", CallName: "task_checklist", Output: checklist, Error: "" },
    });
    const replayed = fromView(
      view({
        history: [
          { role: "assistant", tool_calls: [{ id: "t", function: { name: "task_checklist", arguments: "{}" } }] },
          { role: "tool", tool_call_id: "t", content: checklist },
        ],
      }),
      [],
    );
    for (const state of [live, replayed]) {
      expect(state.items).toEqual([]);
      expect(state.checklist).toMatchObject([{ title: "x" }]);
    }
  });

  it("shows a skill load; usage and the policy are not part of the transcript", () => {
    const state = run(
      emptyTimeline,
      named("read_skill", '{"name":"go"}'),
      { delta_kind: "skill_load", tool_result: { Status: "success", CallID: "t", CallName: "read_skill", Output: "body", Error: "" } },
      { delta_kind: "agent_usage", content: '{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}' },
      { delta_kind: "hitl_policy_changed", content: "strict" },
    );
    expect(state.items).toMatchObject([{ text: "Skill loaded: go" }]);
    expect(state.usage?.total_tokens).toBe(3);
    expect(state.policy).toBe("strict");
    expect(reduce(state, { type: "policy", policy: "full", policies: ["full"] })).toMatchObject({ policy: "full", items: state.items });
  });
});
