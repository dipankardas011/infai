import { Syntax } from "../../ui/Syntax";
import { type ReactNode, useEffect, useState } from "react";
import { Link } from "react-router";
import { api } from "../../lib/api";
import { cx } from "../../lib/cx";
import { contextTokens, count } from "../../lib/format";
import { agentIcon, kindName } from "../../lib/icons";
import { nilId, oneLine } from "../../lib/text";
import type { McpPrompt, McpResource, McpStatus, SessionIdentity, SessionInfo, SessionMeta, SessionStatus, Task, TokenUsage } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Dialog } from "../../ui/Dialog";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Icon } from "../../ui/Icon";
import { Status } from "../../ui/Status";
import { Meter } from "../../ui/Meter";
import { Checklist } from "./Checklist";
import styles from "./Stats.module.css";

const time = (value?: string) => (value ? new Date(value).toLocaleString() : "—");

function Fold({ title, count, bad, children }: { title: string; count?: number; bad?: boolean; children: ReactNode }) {
  return (
    <details className={cx(bad && styles.bad)}>
      <summary>
        {title} <span>{count}</span>
      </summary>
      {children}
    </details>
  );
}

function List({ rows }: { rows: [string, string][] }) {
  return (
    <dl className={styles.facts}>
      {rows.map(([name, about]) => (
        <div key={name}>
          <dd>{name}</dd>
          <dt>{about}</dt>
        </div>
      ))}
    </dl>
  );
}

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
  const facts: [string, string | undefined][] = meta
    ? [
        ["Model", `${meta.provider}/${meta.model}`],
        ["Project", projectName(meta.project_id)],
        ["Folder", meta.cwd],
        ["Budget", meta.max_turns ? `${meta.max_turns} turns` : undefined],
        ["Started", time(meta.created_at)],
        ["Last active", time(meta.updated_at)],
        ["Ended because", meta.conclusion?.status === status ? meta.conclusion.reason : undefined],
        ["Session id", meta.id],
      ]
    : [];
  const tokens: [string, number | undefined][] = usage
    ? [
        ["Input", usage.prompt_tokens],
        ["From cache", usage.prompt_tokens_details?.cached_tokens],
        ["Cache write", usage.prompt_tokens_details?.cache_write_tokens],
        ["Output", usage.completion_tokens],
        ["Thinking", usage.completion_tokens_details?.reasoning_tokens],
        ["Total", usage.total_tokens],
      ]
    : [];
  const tools = info?.tools?.map((t) => t.function?.name ?? t.name) ?? [];
  const skills = info?.skills ?? [];
  const done = tasks.filter((t) => t.status === "completed").length;

  return (
    <Dialog title="Session stats" onClose={onClose}>
      <div className={styles.scrolls} tabIndex={0} data-autofocus>
        {error && <Notice error>{error}</Notice>}
        <header className={styles.head}>
          <h2>{meta?.name || "Untitled session"}</h2>
          <Status status={status} />
          <span>
            <Icon name={agentIcon(meta?.agent_kind)} /> {kindName(meta?.agent_kind)}
          </span>
        </header>

        <section className={styles.context}>
          <h3>Context</h3>
          <p>
            <b>{contextWindow ? `${percent}%` : count(used)}</b>{" "}
            {contextWindow ? `${count(used)} of ${count(contextWindow)} tokens used, ${count(Math.max(0, contextWindow - used))} left` : "tokens used; the model's limit is not known"}
          </p>
          <Meter wide value={used} max={contextWindow} label="context used" />
        </section>

        {tokens.length > 0 && (
          <section>
            <h3>Tokens in the last turn</h3>
            <dl className={styles.figures}>
              {tokens
                .filter(([, v]) => v)
                .map(([k, v]) => (
                  <div key={k} title={v!.toLocaleString()}>
                    <dt>{k}</dt>
                    <dd>{count(v!)}</dd>
                  </div>
                ))}
            </dl>
          </section>
        )}

        <section>
          <h3>Details</h3>
          <dl className={styles.facts}>
            {facts
              .filter(([, v]) => v)
              .map(([k, v]) => (
                <div key={k}>
                  <dt>{k}</dt>
                  <dd>{v}</dd>
                </div>
              ))}
          </dl>
        </section>

        {relatives.length > 0 && (
          <section>
            <h3>Agents</h3>
            <ul className={styles.agents}>
              {relatives.map((r) => (
                <li key={r.id}>
                  <Icon name={agentIcon(r.agent_kind)} />
                  <Link to={`/sessions/${r.id}`} onClick={onClose}>
                    {r.name || r.id}
                  </Link>
                  <small>{r.id === meta?.parent_id ? "caller" : kindName(r.agent_kind)}</small>
                  <Status status={r.status} />
                </li>
              ))}
            </ul>
          </section>
        )}

        {tasks.length > 0 && (
          <section>
            <h3>
              Tasks {done}/{tasks.length}
            </h3>
            <Meter wide value={done} max={tasks.length} label="tasks done" />
            <Checklist tasks={tasks} />
          </section>
        )}

        <section className={styles.folds}>
          {tools.length > 0 && (
            <Fold title="Tools" count={tools.length}>
              <ul className={styles.names}>
                {tools.map((name) => (
                  <li key={name}>{name}</li>
                ))}
              </ul>
            </Fold>
          )}
          {skills.length > 0 && (
            <Fold title="Skills" count={skills.length}>
              <List rows={skills.map((s) => [s.name, oneLine(s.description)])} />
            </Fold>
          )}
          {mcp.length > 0 && (
            <Fold title="MCP servers unavailable" count={mcp.length} bad>
              <List rows={mcp.map((s) => [s.server, s.reason ?? ""])} />
            </Fold>
          )}
          {prompts.length > 0 && (
            <Fold title="MCP prompts" count={prompts.length}>
              <List rows={prompts.map((p) => [`/${p.server}:${p.name}`, p.description ?? ""])} />
            </Fold>
          )}
          {resources.length > 0 && (
            <Fold title="MCP resources" count={resources.length}>
              <List rows={resources.map((r) => [`#${r.uri}`, r.name ?? ""])} />
            </Fold>
          )}
          {meta?.eval_bash_script && (
            <Fold title="Acceptance script">
              <pre><Syntax language="bash" text={meta.eval_bash_script} /></pre>
            </Fold>
          )}
        </section>
      </div>
      <Actions>
        <Button onClick={onClose}>
          Back <kbd>Esc</kbd>
        </Button>
      </Actions>
    </Dialog>
  );
}

