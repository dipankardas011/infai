import { type FormEvent, useState } from "react";
import { http, serverInput } from "../../lib/mcp";
import { inSelectList } from "../../lib/keys";
import type { McpServer, McpServerInput } from "../../lib/types";
import { Button } from "../../ui/Button";
import { PromptCard } from "../../ui/Card";
import { CheckField, Field } from "../../ui/Field";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Select } from "../../ui/Select";
import { TextArea, TextInput } from "../../ui/TextInput";

// Transport, name and authentication kind are fixed once stored: a different
// one is a different server.
export function ServerForm({
  server,
  taken,
  onSave,
  onCancel,
}: {
  server?: McpServer;
  taken: string[];
  onSave: (input: McpServerInput) => Promise<void>;
  onCancel: () => void;
}) {
  const [transport, setTransport] = useState(server?.transport ?? http);
  const [oauth, setOauth] = useState(server?.auth === "oauth");
  const [credential, setCredential] = useState(server && server.auth !== "oauth" ? server.auth : "none");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const remote = transport === http;
  const keep = server ? "empty keeps the stored value" : "";

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const name = server?.name ?? String(data.get("name") ?? "").trim();
    if (!server && taken.includes(name)) return setError(`a server named ${name} is already configured`);
    try {
      const input = serverInput(data, name, transport, oauth, credential);
      setError("");
      setSaving(true);
      await onSave(input);
    } catch (err) {
      setError((err as Error).message);
      setSaving(false);
    }
  };

  return (
    <PromptCard as="form" tag="draft" onSubmit={submit} onKeyDown={(e) => e.key === "Escape" && !inSelectList(e.target) && onCancel()}>
      <b>{server ? `Edit ${server.name}` : "Add an MCP server"}</b>
      <Field label="Transport">
        <Select value={transport} onChange={(e) => setTransport(e.target.value)} disabled={!!server} autoFocus={!server}>
          <option>{http}</option>
          <option>stdio</option>
        </Select>
      </Field>
      <Field label="Name">
        <TextInput name="name" required defaultValue={server?.name} disabled={!!server} placeholder="letters, digits, _ or -" />
      </Field>
      {remote ? (
        <>
          <Field label="URL">
            <TextInput name="url" required defaultValue={server?.url} placeholder="https://host/mcp" autoFocus={!!server} />
          </Field>
          <Field label="OAuth">
            <Select value={oauth ? "yes" : "no"} onChange={(e) => setOauth(e.target.value === "yes")} disabled={!!server}>
              <option>no</option>
              <option>yes</option>
            </Select>
          </Field>
          {!oauth && (
            <Field label="Credential">
              <Select value={credential} onChange={(e) => setCredential(e.target.value)} disabled={!!server}>
                <option>none</option>
                <option>bearerToken</option>
                <option>headers</option>
              </Select>
            </Field>
          )}
          {!oauth && credential === "bearerToken" && (
            <Field label="Bearer token">
              <TextInput type="password" name="bearer" placeholder={keep} autoComplete="off" />
            </Field>
          )}
          {!oauth && credential === "headers" && (
            <>
              <Field label="Headers, one Name=Value per line">
                <TextArea name="headers" rows={3} placeholder={keep} />
              </Field>
              {server && (
                <CheckField name="clear_headers">
                  remove the stored headers
                </CheckField>
              )}
            </>
          )}
          <Field label="Timeout">
            <TextInput name="timeout" inputMode="numeric" defaultValue={server?.timeout_seconds} placeholder="seconds, empty means 60" />
          </Field>
        </>
      ) : (
        <>
          <Field label="Command">
            <TextInput name="command" required defaultValue={server?.command} placeholder="the executable, without a shell" autoFocus={!!server} />
          </Field>
          <Field label="Arguments, one per line">
            <TextArea name="args" rows={3} defaultValue={server?.args?.join("\n")} />
          </Field>
          <Field label="Environment, one NAME=value per line">
            <TextArea name="env" rows={3} placeholder={keep} />
          </Field>
          {server && (
            <CheckField name="clear_env">
              remove the stored environment
            </CheckField>
          )}
        </>
      )}
      {error && <Notice error>{error}</Notice>}
      <Actions>
        <Button type="submit" variant="primary" disabled={saving}>
          Save
        </Button>
        <Button onClick={onCancel}>
          Cancel <kbd>Esc</kbd>
        </Button>
      </Actions>
    </PromptCard>
  );
}
