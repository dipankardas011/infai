import type { FormEvent } from "react";
import type { McpPrompt } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Dialog } from "../../ui/Dialog";
import { Field } from "../../ui/Field";
import { Actions } from "../../ui/Layout";
import { TextInput } from "../../ui/TextInput";

export function PromptForm({
  prompt,
  preset,
  onRender,
  onClose,
}: {
  prompt: McpPrompt;
  preset: Record<string, string>;
  onRender: (args: Record<string, string>) => void;
  onClose: () => void;
}) {
  const fields = (prompt.arguments ?? []).filter((a) => a.name);
  const focus = fields.find((a) => a.required && !preset[a.name]) ?? fields[0];
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    // A blank value is left out, so the server applies its own default.
    const args = Object.fromEntries(fields.map((a) => [a.name, String(data.get(a.name)).trim()]).filter(([, v]) => v));
    onClose();
    onRender(args);
  };
  return (
    <Dialog title={`${prompt.server}:${prompt.name}`} onClose={onClose}>
      <form onSubmit={submit}>
        <b>
          {prompt.server}:{prompt.name}
        </b>
        <p>{prompt.description}</p>
        {fields.map((a) => (
          <Field
            key={a.name}
            label={
              <>
                {a.name}
                {a.required && " *"} <small>{a.description}</small>
              </>
            }
          >
            <TextInput name={a.name} required={a.required} defaultValue={preset[a.name] ?? ""} data-autofocus={a === focus || undefined} />
          </Field>
        ))}
        <Actions>
          <Button type="submit" variant="primary">
            Render
          </Button>
          <Button onClick={onClose}>
            Cancel
          </Button>
        </Actions>
      </form>
    </Dialog>
  );
}
