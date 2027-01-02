import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { api } from "../../lib/api";
import type { LoginUpdate, Model, ProviderAuthMethod } from "../../lib/types";
import { confirmDialog } from "../../ui/Ask";
import { Button } from "../../ui/Button";
import { Card, PromptCard } from "../../ui/Card";
import { ExternalLink } from "../../ui/ExternalLink";
import { Field } from "../../ui/Field";
import { Actions, Empty, Rows, RowText } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Page } from "../../ui/Page";
import { Select } from "../../ui/Select";
import { TextInput } from "../../ui/TextInput";
import { genericSchema } from "./genericSchema";

// contracts.DeepSeek, Codex and ClaudeCLI.
const managed = [
  { id: "deepseek", name: "DeepSeek" },
  { id: "openai-codex", name: "OpenAI Codex" },
  { id: "claude-cli", name: "Claude (via your local Claude Code login)" },
];

export function Providers() {
  const [models, setModels] = useState<Model[]>([]);
  const [provider, setProvider] = useState("");
  const [methods, setMethods] = useState<ProviderAuthMethod[]>([]);
  const [method, setMethod] = useState("");
  const [update, setUpdate] = useState<LoginUpdate>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  const login = useRef<AbortController | null>(null);
  const methodRequest = useRef(0);

  const fail = (e: Error) => setMessage({ text: e.message, error: true });
  const refresh = useCallback(() => {
    api.models().then((all) => setModels(all.sort((a, b) => `${a.provider_name}/${a.model_name}`.localeCompare(`${b.provider_name}/${b.model_name}`))), fail);
  }, []);
  useEffect(refresh, [refresh]);
  useEffect(() => () => login.current?.abort(), []);

  const choose = (id: string) => {
    const request = ++methodRequest.current;
    setProvider(id);
    setMethods([]);
    setMethod("");
    setUpdate(undefined);
    setMessage(undefined);
    if (!id || id === "custom") return;
    api.providerAuthMethods(id).then((all) => {
      if (request !== methodRequest.current) return;
      setMethods(all);
      if (!all.length) return setMessage({ text: `provider "${id}" has no supported authentication methods`, error: true });
      setMethod(all[0].method);
    }, (error: Error) => {
      if (request === methodRequest.current) fail(error);
    });
  };
  const chosen = methods.find((m) => m.method === method);

  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const form = e.currentTarget;
    const credential = String(new FormData(form).get("credential") ?? "").trim();
    const controller = new AbortController();
    login.current = controller;
    setBusy(true);
    setUpdate(undefined);
    setMessage(undefined);
    try {
      await api.providerLogin(
        { provider_id: provider, method, ...(credential && { credential }) },
        (next) => setUpdate((current) => (next.challenge?.verification_url ? next : current)),
        controller.signal,
      );
      form.reset();
      setUpdate(undefined);
      setMessage({ text: `Logged in to ${provider}`, error: false });
      refresh();
    } catch (err) {
      setUpdate(undefined);
      if (!controller.signal.aborted) fail(err as Error);
    } finally {
      setBusy(false);
    }
  };

  const logout = async (id: string) => {
    if (!(await confirmDialog({ title: "Log out", message: `Log out of ${id}?`, action: "Log out", danger: true }))) return;
    api.providerLogout({ provider_id: id }).then(() => {
      setMessage({ text: `Logged out of ${id}`, error: false });
      refresh();
    }, fail);
  };
  const loggedIn = managed.filter((p) => models.some((m) => m.provider_name === p.id));

  return (
    <Page title="Providers" about="Who does the thinking: the accounts infaiw may call, and the models they offer.">
      {message && (
        <Notice error={message.error} role="status">
          {message.text}
        </Notice>
      )}
      <h2>Log in</h2>
      <Card as="form" onSubmit={submit}>
        <Field label="Provider">
          <Select value={provider} onChange={(e) => choose(e.target.value)} disabled={busy} autoFocus>
            <option value="">Select a provider</option>
            {managed.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
            <option value="custom">Custom OpenAI-compatible</option>
          </Select>
        </Field>
        {provider === "custom" && (
          <>
            <p>
              Custom providers are configured in <code>$XDG_CONFIG_HOME/infai/harness/models.json</code> on the server; restart it
              afterwards.
            </p>
            <pre>{genericSchema}</pre>
          </>
        )}
        {methods.length > 1 && (
          <Field label="Authentication">
            <Select value={method} onChange={(e) => setMethod(e.target.value)} disabled={busy}>
              {methods.map((m) => (
                <option key={m.method} value={m.method}>
                  {m.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
        {chosen?.secret_input && (
          <Field label={chosen.name}>
            <TextInput type="password" name="credential" required autoComplete="off" />
          </Field>
        )}
        {chosen && (
          <>
            {chosen.description && <p className="dim">{chosen.description}</p>}
            <Actions>
              <Button type="submit" variant="primary" disabled={busy}>
                {busy ? "Waiting…" : "Log in"}
              </Button>
              {busy && (
                <Button onClick={() => login.current?.abort()}>
                  Cancel
                </Button>
              )}
            </Actions>
          </>
        )}
      </Card>
      {update?.challenge?.verification_url && (
        <PromptCard>
          <div>Open this URL to authorize infaiw:</div>
          <ExternalLink url={update.challenge.verification_url} autoFocus />
          {update.challenge.user_code && (
            <div>
              Enter code: <code>{update.challenge.user_code}</code>
            </div>
          )}
        </PromptCard>
      )}
      {loggedIn.length > 0 && (
        <>
          <h2>Logged in</h2>
          <Rows>
            {loggedIn.map((p) => (
              <li key={p.id}>
                <RowText>{p.name}</RowText>
                <Button variant="danger" size="sm" onClick={() => void logout(p.id)}>
                  Log out
                </Button>
              </li>
            ))}
          </Rows>
        </>
      )}
      <h2>Models</h2>
      {models.length === 0 ? (
        <Empty>No provider models configured.</Empty>
      ) : (
        <Rows>
          {models.map((m) => (
            <li key={`${m.provider_name}/${m.model_name}`}>
              <RowText>
                {m.provider_name}/{m.model_name}
                <small>
                  ctx {m.context_window?.toLocaleString() ?? "?"}
                  {!!m.thinking_levels?.length && ` · thinking ${m.thinking_levels.join(", ")}`}
                </small>
              </RowText>
            </li>
          ))}
        </Rows>
      )}
    </Page>
  );
}
