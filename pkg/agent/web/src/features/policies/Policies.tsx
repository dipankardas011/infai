import { type FormEvent, useEffect, useState } from "react";
import { api } from "../../lib/api";
import { inSelectList } from "../../lib/keys";
import type { Policies as PolicySet } from "../../lib/types";
import { confirmDialog } from "../../ui/Ask";
import { Tag } from "../../ui/Badge";
import { Button } from "../../ui/Button";
import { Card, PromptCard } from "../../ui/Card";
import { Field } from "../../ui/Field";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Page } from "../../ui/Page";
import { Select } from "../../ui/Select";
import { TextInput } from "../../ui/TextInput";
import styles from "./Policies.module.css";

// auditor.DefaultHITLPolicyName
const builtIn = "default";
// tui.hitlPolicyTools; an unlisted tool keeps the engine's human fallback.
const tools = [
  "read",
  "list",
  "glob",
  "grep",
  "read_skill",
  "task_checklist",
  "recall_memories",
  "inspect_memory",
  "write",
  "edit",
  "bash",
  "webfetch",
  "websearch",
  "git_status",
  "delegate_sidecar_loop",
  "delegate_background_sidecar_loop",
  "browser_clients",
  "browser_navigate",
  "browser_read",
  "browser_act",
  "browser_scroll",
  "mcp_*",
];
const decisions = ["deny", "human", "allow"];
const mark: Record<string, string> = { allow: "✓ allow", deny: "✗ deny", human: "i human" };
const note = "Existing sessions keep their current policy until switched; new and resumed sessions use the latest definition.";

export function Policies() {
  const [set, setSet] = useState<PolicySet>();
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  const [adding, setAdding] = useState(false);
  const fail = (e: Error) => setMessage({ text: e.message, error: true });
  useEffect(() => {
    api.policies().then(setSet, fail);
  }, []);
  const policies = [...(set?.policies ?? [])].sort((a, b) => a.name.localeCompare(b.name));

  const create = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const name = String(data.get("name")).trim();
    if (policies.some((p) => p.name === name)) return fail(new Error(`HITL policy "${name}" already exists; choose another name`));
    api.createPolicy({ name, policy: Object.fromEntries(tools.map((t) => [t, String(data.get(t))])) }).then((next) => {
      setSet(next);
      setAdding(false);
      setMessage({ text: `Added ${name}`, error: false });
    }, fail);
  };
  const remove = async (name: string) => {
    if (!(await confirmDialog({ title: "Remove policy", message: `Remove ${name}?`, action: "Remove", danger: true }))) return;
    api.removePolicy(name).then((next) => {
      setSet(next);
      setMessage({ text: `Removed ${name}. ${note}`, error: false });
    }, fail);
  };

  return (
    <Page title="Tool policies" about="What an agent may do on its own, and what it must ask you about first.">
      {message && (
        <Notice error={message.error} role="status">
          {message.text}
        </Notice>
      )}
      {adding ? (
        <PromptCard as="form" tag="draft" onSubmit={create} onKeyDown={(e) => e.key === "Escape" && !inSelectList(e.target) && setAdding(false)}>
          <b>New policy</b>
          <Field label="Name">
            <TextInput name="name" required placeholder="letters, digits, _ or -" autoFocus />
          </Field>
          <div className={styles.grid}>
            {tools.map((tool) => (
              <Field key={tool} label={tool}>
                <Select name={tool} defaultValue="human">
                  {decisions.map((d) => (
                    <option key={d}>{d}</option>
                  ))}
                </Select>
              </Field>
            ))}
          </div>
          <Actions>
            <Button type="submit" variant="primary">
              Save
            </Button>
            <Button onClick={() => setAdding(false)}>
              Cancel <kbd>Esc</kbd>
            </Button>
          </Actions>
        </PromptCard>
      ) : (
        <Actions>
          <Button variant="primary" onClick={() => setAdding(true)} autoFocus>
            New policy
          </Button>
        </Actions>
      )}
      {policies.map((p) => (
        <Card as="section" key={p.name} className={styles.policy}>
          <h2>
            {p.name}{" "}
            {p.name === builtIn ? (
              <Tag>built in, read-only</Tag>
            ) : (
              <Button size="sm" variant="danger" onClick={() => void remove(p.name)}>
                Remove
              </Button>
            )}
          </h2>
          <dl className={styles.grid}>
            {[...new Set([...tools, ...Object.keys(p.decisions)])].sort().map((tool) => (
              <div key={tool} className={styles[p.decisions[tool] || "human"]}>
                <dt>{tool}</dt>
                <dd>{mark[p.decisions[tool] || "human"] ?? p.decisions[tool]}</dd>
              </div>
            ))}
          </dl>
        </Card>
      ))}
    </Page>
  );
}
