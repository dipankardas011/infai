import { type FormEvent, useEffect, useState } from "react";
import { api } from "../../lib/api";
import { inSelectList } from "../../lib/keys";
import type { IconName } from "../../lib/icons";
import { byDecision, type Decision, policySummary, policyTools } from "../../lib/policy";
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
import { Icon } from "../../ui/Icon";
import styles from "./Policies.module.css";

// auditor.DefaultHITLPolicyName
const builtIn = "default";
const decisions = ["deny", "human", "allow"];
const groups: { decision: Decision; title: string; icon: IconName }[] = [
  { decision: "allow", title: "Runs on its own", icon: "check" },
  { decision: "human", title: "Asks you first", icon: "person" },
  { decision: "deny", title: "Blocked", icon: "cross" },
];

function Rules({ decisions }: { decisions: Record<string, string> }) {
  const tools = byDecision(decisions);
  return (
    <div className={styles.rules}>
      {groups.map(({ decision, title, icon }) => (
        <section key={decision} className={styles[decision]}>
          <h3>
            <Icon name={icon} /> {title} <span>{tools[decision].length}</span>
          </h3>
          {tools[decision].length > 0 ? (
            <ul>
              {tools[decision].map((tool) => (
                <li key={tool}>{tool}</li>
              ))}
            </ul>
          ) : (
            <small>nothing</small>
          )}
        </section>
      ))}
    </div>
  );
}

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
    api.createPolicy({ name, policy: Object.fromEntries(policyTools.map((t) => [t, String(data.get(t))])) }).then((next) => {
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
            {policyTools.map((tool) => (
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
          <p>{policySummary(p.decisions).text}</p>
          <Rules decisions={p.decisions} />
        </Card>
      ))}
    </Page>
  );
}
