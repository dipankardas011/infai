import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../../lib/api";
import { found, http, tokenState } from "../../lib/mcp";
import type { LoginUpdate, McpServer, McpServerInput } from "../../lib/types";
import { confirmDialog } from "../../ui/Ask";
import { Tag } from "../../ui/Badge";
import { Button } from "../../ui/Button";
import { PromptCard } from "../../ui/Card";
import { ExternalLink } from "../../ui/ExternalLink";
import { Actions, Empty, Rows, RowText } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Page } from "../../ui/Page";
import { ServerForm } from "./ServerForm";

const staleNote =
  "A session that was already using this server keeps its old credential — close and reopen it for the change to take effect.";

export function Mcp() {
  const [servers, setServers] = useState<McpServer[]>([]);
  // undefined: closed; null: adding.
  const [editing, setEditing] = useState<McpServer | null | undefined>();
  const [log, setLog] = useState<string[]>([]);
  const [auth, setAuth] = useState<{ name: string; update?: LoginUpdate }>();
  const login = useRef<AbortController | null>(null);

  const say = (line: string) => setLog((lines) => [...lines, line]);
  const refresh = useCallback(() => api.mcpServers().then(setServers, (e: Error) => say(e.message)), []);
  useEffect(() => void refresh(), [refresh]);
  useEffect(() => () => login.current?.abort(), []);

  const probe = (name: string) => {
    say(`Probing ${name}…`);
    return api.probeMcpServer(name).then(
      (p) => say(found(p)),
      (e: Error) => say(e.message),
    );
  };

  const authorize = async (name: string) => {
    const controller = new AbortController();
    login.current?.abort();
    login.current = controller;
    setAuth({ name });
    try {
      await api.loginMcpServer(
        name,
        (next) => setAuth((current) => ({ name, update: { ...current?.update, ...next } })),
        controller.signal,
      );
      say(`Authorized ${name}`);
      say(staleNote);
      return true;
    } catch (e) {
      say(controller.signal.aborted ? `Authorization of ${name} cancelled` : (e as Error).message);
      return false;
    } finally {
      setAuth(undefined);
      void refresh();
    }
  };

  const save = async (input: McpServerInput) => {
    const adding = !editing;
    if (adding) await api.addMcpServer(input);
    else await api.editMcpServer(input.name, input);
    setEditing(undefined);
    setLog([`Saved ${input.name}`]);
    await refresh();
    if (adding && input.config.oauth && !(await authorize(input.name))) return;
    if (!adding && input.config.oauth) say("Authorize again if the client details changed.");
    await probe(input.name);
  };

  const remove = async (name: string) => {
    const message = `Remove ${name} and its stored authorization?`;
    if (!(await confirmDialog({ title: "Remove MCP server", message, action: "Remove", danger: true }))) return;
    api.removeMcpServer(name).then(
      () => {
        setLog([`Removed ${name}`]);
        void refresh();
      },
      (e: Error) => say(e.message),
    );
  };

  return (
    <Page title="MCP servers" about="Extra tools, prompts and resources that sessions can reach.">
      <Actions>
        <Button variant="primary" onClick={() => setEditing(null)} autoFocus>
          Add server
        </Button>
      </Actions>
      {editing !== undefined && (
        <ServerForm
          key={editing?.name ?? ""}
          server={editing ?? undefined}
          taken={servers.map((s) => s.name)}
          onSave={save}
          onCancel={() => setEditing(undefined)}
        />
      )}
      {auth && (
        <PromptCard>
          <div>Authorizing {auth.name}…</div>
          {auth.update?.url && (
            <>
              <div>Open this URL to authorize infaiw:</div>
              <ExternalLink url={auth.update.url} autoFocus />
            </>
          )}
          {auth.update?.callback && <small>callback {auth.update.callback}</small>}
          <Actions>
            <Button onClick={() => login.current?.abort()}>
              Cancel
            </Button>
          </Actions>
        </PromptCard>
      )}
      {log.length > 0 && (
        <Notice role="status">{log.join("\n")}</Notice>
      )}
      {servers.length === 0 ? (
        <Empty>None configured.</Empty>
      ) : (
        <Rows>
          {servers.map((s) => (
            <li key={s.name}>
              <RowText>
                <b>{s.name}</b> <Tag>{s.transport}</Tag> <Tag>{s.auth}</Tag>
                <small>{s.transport === http ? s.url : [s.command, ...(s.args ?? [])].join(" ")}</small>
                <small>
                  {[s.timeout_seconds && `timeout ${s.timeout_seconds}s`, tokenState(s)].filter(Boolean).join(" · ")}
                </small>
              </RowText>
              <Button size="sm" onClick={() => void probe(s.name)}>
                Probe
              </Button>
              {s.auth === "oauth" && (
                <Button size="sm" onClick={() => void authorize(s.name)} disabled={!!auth}>
                  Authorize
                </Button>
              )}
              <Button size="sm" onClick={() => setEditing(s)}>
                Edit
              </Button>
              <Button size="sm" variant="danger" onClick={() => void remove(s.name)}>
                Remove
              </Button>
            </li>
          ))}
        </Rows>
      )}
    </Page>
  );
}
