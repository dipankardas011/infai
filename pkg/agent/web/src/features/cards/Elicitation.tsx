import { type FormEvent, useState } from "react";
import { api } from "../../lib/api";
import { inSelectList } from "../../lib/keys";
import type { Elicitation, ElicitProperty } from "../../lib/types";
import { Button } from "../../ui/Button";
import { PromptCard } from "../../ui/Card";
import { Field } from "../../ui/Field";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Select } from "../../ui/Select";
import { TextInput } from "../../ui/TextInput";
import styles from "./Cards.module.css";

function Property({ name, property, required }: { name: string; property: ElicitProperty; required: boolean }) {
  let input;
  if (property.enum) {
    // Values are submitted by index so that non-string members keep their type.
    const selected = property.enum.indexOf(property.default);
    input = (
      <Select name={name} required={required} defaultValue={selected < 0 ? "" : String(selected)}>
        <option value="">—</option>
        {property.enum.map((value, i) => (
          <option key={i} value={i}>
            {property.enumNames?.[i] ?? String(value)}
          </option>
        ))}
      </Select>
    );
  } else if (property.type === "boolean") {
    input = <input type="checkbox" name={name} defaultChecked={property.default === true} />;
  } else {
    const numeric = property.type === "number" || property.type === "integer";
    input = (
      <TextInput
        name={name}
        type={numeric ? "number" : "text"}
        step={property.type === "number" ? "any" : undefined}
        required={required}
        defaultValue={property.default === undefined ? "" : String(property.default)}
      />
    );
  }
  return (
    <Field
      label={
        <>
          {property.title ?? name}
          {required && " *"}
          {property.description && <small> {property.description}</small>}
        </>
      }
    >
      {input}
    </Field>
  );
}

function values(form: FormData, properties: Record<string, ElicitProperty>) {
  const content: Record<string, unknown> = {};
  for (const [name, property] of Object.entries(properties)) {
    const raw = form.get(name);
    if (property.type === "boolean" && !property.enum) content[name] = raw !== null;
    else if (raw === null || raw === "") continue;
    else if (property.enum) content[name] = property.enum[Number(raw)];
    else if (property.type === "number" || property.type === "integer") content[name] = Number(raw);
    else content[name] = String(raw);
  }
  return content;
}

// Mount keyed by request id.
export function ElicitationCard({ sessionId, request, onDone }: { sessionId: string; request: Elicitation; onDone: () => void }) {
  const [error, setError] = useState("");
  const properties = request.schema?.properties ?? {};
  const required = new Set([
    ...(request.schema?.required ?? []),
    ...Object.keys(properties).filter((name) => properties[name].required),
  ]);
  // Required first, as the TUI orders them.
  const fields = Object.entries(properties).sort(([a], [b]) => Number(required.has(b)) - Number(required.has(a)) || a.localeCompare(b));

  const answer = async (action: string, content?: Record<string, unknown>) => {
    setError("");
    try {
      await api.elicit(sessionId, request.id, action, content);
      onDone();
    } catch (e) {
      setError((e as Error).message);
    }
  };

  return (
    <PromptCard
      as="form"
      className={styles.card}
      tabIndex={-1}
      onSubmit={(e: FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        void answer("accept", values(new FormData(e.currentTarget), properties));
      }}
      onKeyDown={(e) => {
        // Esc answers the question; it does not cancel the whole turn.
        if (e.key !== "Escape" || inSelectList(e.target)) return;
        e.preventDefault();
        void answer("cancel");
      }}
    >
      <div>
        <b>{request.server}</b> asks: {request.message}
      </div>
      {fields.map(([name, property]) => (
        <Property key={name} name={name} property={property} required={required.has(name)} />
      ))}
      <Actions>
        <Button type="submit" variant="primary">
          Accept
        </Button>
        <Button onClick={() => void answer("decline")}>
          Decline
        </Button>
        <Button onClick={() => void answer("cancel")}>
          Cancel <kbd>Esc</kbd>
        </Button>
        <small>from the message box, press Tab first</small>
      </Actions>
      {error && <Notice error>{error}</Notice>}
    </PromptCard>
  );
}
