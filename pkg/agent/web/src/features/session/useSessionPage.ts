import { useEffect, useRef, useState } from "react";
import { api } from "../../lib/api";
import { nilId } from "../../lib/text";
import { isRunning } from "../../lib/timeline";
import type { McpPrompt, Model, SessionSummary } from "../../lib/types";
import type { ComposerHandle } from "../composer/Composer";
import type { NotebookHandle } from "../notebook/Notebook";
import { useSession } from "./useSession";

export type Open =
  | { kind: "stats" }
  | { kind: "models"; models: Model[] }
  | { kind: "prompt"; prompt: McpPrompt; preset: Record<string, string> };

// What the session page knows: the stream, and what the reader has open.
export function useSessionPage(id: string, sessions: SessionSummary[], onChange: () => void) {
  const session = useSession(id);
  const { timeline, meta: viewMeta, info, connection, closed } = session;
  const meta = viewMeta ?? sessions.find((s) => s.id === id);
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  // Answered here, but the resolution event has not arrived yet.
  const [answered, setAnswered] = useState("");
  const [open, setOpen] = useState<Open>();
  const [thinkingChoice, setThinking] = useState<string | null>(null);
  const [parentName, setParentName] = useState("");
  const composer = useRef<ComposerHandle>(null);
  const transcript = useRef<NotebookHandle>(null);
  // The tool call shown in the drawer.
  const [toolId, setToolId] = useState<number | null>(null);
  const [armed, setArmed] = useState(false);

  const { status } = timeline;
  const live = connection === "live" && !closed;
  const running = live && isRunning(status);
  const concluded = status === "completed" || status === "max_iteration_exhausted" || status === "tombstone";
  // Child agents take no prompts and live and die with their caller.
  const child = meta?.agent_kind === "sidecar_loop" || meta?.agent_kind === "experience_loop";
  const parentId = meta?.parent_id && meta.parent_id !== nilId ? meta.parent_id : "";
  const closable = !child && !closed && connection !== "connecting" && connection !== "failed";
  const thinkingLevels = info?.available_thinking ?? [];
  const thinking = thinkingChoice ?? info?.thinking ?? "";
  const agents = [...new Map([...sessions.filter((s) => s.parent_id === id), ...timeline.children].map((c) => [c.id, c])).values()];

  // The session list shows names and statuses that only the server knows.
  // onChange may return a promise now; an effect must not return it as cleanup.
  useEffect(() => { onChange(); }, [onChange, status, viewMeta?.id, viewMeta?.name, closed]);
  useEffect(() => {
    if (parentId) api.identity(parentId).then((p) => setParentName(p.name), () => {});
  }, [parentId]);

  return {
    ...session,
    id,
    meta,
    onChange,
    message,
    setMessage,
    answered,
    setAnswered,
    open,
    setOpen,
    thinking,
    setThinking,
    thinkingLevels,
    armed,
    setArmed,
    parentName,
    parentId,
    composer,
    transcript,
    toolId,
    setToolId,
    live,
    running,
    concluded,
    child,
    closable,
    agents,
  };
}

export type SessionPage = ReturnType<typeof useSessionPage>;
