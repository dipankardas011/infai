import { useEffect, useState } from "react";
import { Link } from "react-router";
import { api } from "../../lib/api";
import { contextTokens, count } from "../../lib/format";
import { nilId, oneLine } from "../../lib/text";
import type { McpPrompt, McpResource, McpStatus, SessionIdentity, SessionInfo, SessionMeta, SessionStatus, Task, TokenUsage } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Dialog } from "../../ui/Dialog";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Checklist } from "./Checklist";
import styles from "./Stats.module.css";

const time = (value?: string) => (value ? new Date(value).toLocaleString() : "—");

export function Stats({
  id,
  status,
  info,
  usage,
  contextWindow,
  tasks,
  prompts,
  resources,
  mcp,
  childIds,
  projectName,
  onClose,
}: {
  id: string;
  status: SessionStatus;
  info: SessionInfo | null;
  usage: TokenUsage | null;
  contextWindow: number;
  tasks: Task[];
  prompts: McpPrompt[];
  resources: McpResource[];
  mcp: McpStatus[];
  childIds: string[];
  projectName: (id?: string) => string;
  onClose: () => void;
}) {
  const [meta, setMeta] = useState<SessionMeta>();
  const [relatives, setRelatives] = useState<SessionIdentity[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    api.session(id).then(
      async ({ meta }) => {
        setMeta(meta);
        const parent = meta.parent_id && meta.parent_id !== nilId ? [meta.parent_id] : [];
        const ids = [...new Set([...parent, ...(meta.offsprings ?? []), ...childIds])];
        if (ids.length) setRelatives(await api.identities(ids));
      },
      (e: Error) => setError(e.message),
    );
  }, [id]);

  const used = contextTokens(usage);
  const percent = contextWindow ? Math.min(100, Math.round((used * 100) / contextWindow)) : 0;
  const fields: [string, string | undefined][] = meta
    ? [
        ["name", meta.name || "Untitled session"],
        ["session", meta.id],
        ["kind", meta.agent_kind || "interactive"],
        ["status", status.replaceAll("_", " ")],
        ["model", `${meta.model} (${meta.provider})`],
        ["directory", meta.cwd],
        ["project", projectName(meta.project_id)],
        ["project id", meta.project_id],
        ["created", time(meta.created_at)],
        ["updated", time(meta.updated_at)],
        ["budget", meta.max_turns ? `${meta.max_turns} turns` : undefined],
        ["ended", meta.conclusion?.status === status ? meta.conclusion.reason : undefined],
      ]
    : [];
  const tokens: [string, number | undefined][] = usage
    ? [
        ["prompt", usage.prompt_tokens],
        ["cached", usage.prompt_tokens_details?.cached_tokens],
        ["cache write", usage.prompt_tokens_details?.cache_write_tokens],
        ["completion", usage.completion_tokens],
        ["thinking", usage.completion_tokens_details?.reasoning_tokens],
        ["total", usage.total_tokens],
      ]
    : [];

  return (
    <Dialog title="Session stats" onClose={onClose}>
      <div className={styles.scrolls} tabIndex={0} data-autofocus>
        {error && <Notice error>{error}</Notice>}
        <dl>
          {fields
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k}>
                <dt>{k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
        </dl>
        {relatives.length > 0 && (
          <>
            <h3>Tree</h3>
            <ul>
              {relatives.map((r) => (
                <li key={r.id}>
                  {r.id === meta?.parent_id ? "↖ " : "└ "}
                  <Link to={`/sessions/${r.id}`} onClick={onClose}>
                    {r.name || r.id}
                  </Link>{" "}
                  <small>
                    {r.agent_kind} · {r.status?.replaceAll("_", " ")}
                  </small>
                </li>
              ))}
            </ul>
          </>
        )}
        {tasks.length > 0 && (
          <>
            <h3>
              Task checklist {tasks.filter((t) => t.status === "completed").length}/{tasks.length}
            </h3>
            <Checklist tasks={tasks} />
          </>
        )}
        <h3>Context</h3>
        <meter min={0} max={100} value={percent} aria-label="context used" />{" "}
        {count(used)}/{contextWindow ? count(contextWindow) : "?"} ({percent}%)
        {tokens.length > 0 && (
          <>
            <h3>Last turn</h3>
            <dl>
              {tokens
                .filter(([, v]) => v)
                .map(([k, v]) => (
                  <div key={k}>
                    <dt>{k}</dt>
                    <dd>{v!.toLocaleString()}</dd>
                  </div>
                ))}
            </dl>
          </>
        )}
        <h3>Tools</h3>
        <p>{info?.tools?.map((t) => t.function?.name ?? t.name).join(", ") || "—"}</p>
        <h3>Skills</h3>
        <ul>
          {info?.skills?.map((s) => (
            <li key={s.name}>
              {s.name} <small>{oneLine(s.description)}</small>
            </li>
          )) ?? <li>—</li>}
        </ul>
        {(prompts.length > 0 || resources.length > 0 || mcp.length > 0) && (
          <>
            <h3>MCP</h3>
            <ul>
              {mcp.map((s) => (
                <li key={s.server} className={styles.bad}>
                  {s.server}: {s.reason}
                </li>
              ))}
              {prompts.map((p) => (
                <li key={`${p.server}:${p.name}`}>
                  /{p.server}:{p.name} <small>{p.description}</small>
                </li>
              ))}
              {resources.map((r) => (
                <li key={`${r.server}:${r.uri}`}>
                  #{r.uri} <small>{r.name}</small>
                </li>
              ))}
            </ul>
          </>
        )}
        {meta?.eval_bash_script && (
          <>
            <h3>Acceptance script</h3>
            <pre>{meta.eval_bash_script}</pre>
          </>
        )}
      </div>
      <Actions>
        <Button onClick={onClose}>
          Back <kbd>Esc</kbd>
        </Button>
      </Actions>
    </Dialog>
  );
}

