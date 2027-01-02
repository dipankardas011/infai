import { type FormEvent, useEffect, useState } from "react";
import { Button } from "./Button";
import { Dialog } from "./Dialog";
import { Actions } from "./Layout";
import { TextInput } from "./TextInput";
import styles from "./Ask.module.css";

// The themed stand-ins for window.confirm and window.prompt.
interface Options {
  title: string;
  message?: string;
  action: string;
  danger?: boolean;
  // Present: ask for text, starting from this.
  value?: string;
}

type Request = Options & { id: number; done: (answer: string | null) => void };

let show: (request: Request) => void;
let next = 0;

const ask = (options: Options) => new Promise<string | null>((done) => show({ ...options, id: ++next, done }));

export const confirmDialog = (options: Omit<Options, "value">) => ask(options).then((answer) => answer !== null);

export const promptDialog = (options: Omit<Options, "value"> & { value: string }) => ask(options);

export function AskHost() {
  const [request, setRequest] = useState<Request>();
  useEffect(() => {
    show = (incoming) =>
      setRequest((open) => {
        open?.done(null);
        return incoming;
      });
  }, []);
  if (!request) return null;

  const answer = (value: string | null) => {
    setRequest(undefined);
    request.done(value);
  };
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    answer(String(new FormData(e.currentTarget).get("value") ?? ""));
  };
  const asksText = request.value !== undefined;

  return (
    <Dialog key={request.id} title={request.title} onClose={() => answer(null)}>
      <form
        className={styles.ask}
        onSubmit={submit}
        // A held Enter must not answer the question it has just opened.
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.repeat || e.nativeEvent.isComposing)) e.preventDefault();
        }}
      >
        <h2>{request.title}</h2>
        {request.message && <p>{request.message}</p>}
        {asksText && <TextInput name="value" aria-label={request.title} defaultValue={request.value} data-autofocus onFocus={(e) => e.target.select()} />}
        <Actions>
          <Button type="submit" variant={request.danger ? "danger" : "primary"} data-autofocus={!asksText || undefined}>
            {request.action}
          </Button>
          <Button onClick={() => answer(null)}>
            Cancel <kbd>Esc</kbd>
          </Button>
        </Actions>
      </form>
    </Dialog>
  );
}
