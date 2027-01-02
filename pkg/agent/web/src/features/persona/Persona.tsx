import { type FormEvent, useEffect, useState } from "react";
import { api } from "../../lib/api";
import { Button } from "../../ui/Button";
import { Card } from "../../ui/Card";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { Page } from "../../ui/Page";
import { TextArea } from "../../ui/TextInput";

// store.MaxPersona
const maxPersona = 2000;

export function Persona({ onSaved }: { onSaved: () => void }) {
  const [exists, setExists] = useState<boolean>();
  const [text, setText] = useState("");
  const [message, setMessage] = useState<{ text: string; error: boolean }>();
  const fail = (e: Error) => setMessage({ text: e.message, error: true });
  useEffect(() => {
    api.persona().then(setExists, fail);
  }, []);

  const save = (e: { preventDefault: () => void }) => {
    e.preventDefault();
    if (!text.trim()) return fail(new Error("write something first"));
    api.setPersona({ persona: text.trim() }).then(() => {
      setExists(true);
      setMessage({ text: "Persona saved.", error: false });
      onSaved();
    }, fail);
  };

  return (
    <Page
      title="Your persona"
      about="How you work, what you prefer, what infaiw should know about you. Every session reads it in its system prompt, and only you ever change it."
    >
      {exists && <p className="dim">A persona is already set. The server does not send it back; saving replaces it.</p>}
      <Card as="form" onSubmit={(e: FormEvent) => save(e)}>
        <TextArea
          value={text}
          maxLength={maxPersona}
          rows={10}
          aria-label="Persona"
          placeholder="e.g. I write Go and prefer terse answers. Ask before large refactors. Never commit for me."
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "s" && (e.ctrlKey || e.metaKey)) save(e);
          }}
          autoFocus
        />
        <small>
          {text.length}/{maxPersona}
        </small>
        <Actions>
          <Button type="submit" variant="primary">
            Save <kbd>Ctrl+S</kbd>
          </Button>
        </Actions>
      </Card>
      {message && (
        <Notice error={message.error} role="status">
          {message.text}
        </Notice>
      )}
    </Page>
  );
}
