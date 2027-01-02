// One reading of the state of a session or a tool call, for every place that
// shows it.
import type { IconName } from "./icons.ts";

export type Tone = "ready" | "run" | "need" | "bad" | "ended";

export interface StatusLook {
  word: string;
  tone: Tone;
  icon: IconName;
}

// contracts.SessionStatus, then the states of this client's own connection.
const looks: Record<string, StatusLook> = {
  idle: { word: "Ready", tone: "ready", icon: "check" },
  busy: { word: "Working", tone: "run", icon: "progress" },
  compacting: { word: "Compacting", tone: "run", icon: "progress" },
  waiting_approval: { word: "Needs you", tone: "need", icon: "person" },
  completed: { word: "Finished", tone: "ended", icon: "check" },
  max_iteration_exhausted: { word: "Out of turns", tone: "bad", icon: "stop" },
  tombstone: { word: "Ended", tone: "ended", icon: "stop" },
  connecting: { word: "Connecting", tone: "run", icon: "progress" },
  reconnecting: { word: "Reconnecting", tone: "need", icon: "loop" },
  failed: { word: "Not connected", tone: "bad", icon: "cross" },
  // contracts.ToolExecutionStatus, and a call without one yet.
  success: { word: "Succeeded", tone: "ready", icon: "check" },
  error: { word: "Failed", tone: "bad", icon: "cross" },
  denied: { word: "Denied", tone: "bad", icon: "cross" },
  running: { word: "Running", tone: "run", icon: "progress" },
  closed: { word: "Closed", tone: "ended", icon: "stop" },
};

export const statusLook = (status: string): StatusLook => looks[status] ?? { word: status.replaceAll("_", " "), tone: "ended", icon: "pending" };
