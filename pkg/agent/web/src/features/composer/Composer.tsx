import { Advanced } from "../../ui/Advanced";
import { type ReactNode, type Ref, useImperativeHandle, useState, useEffect, useRef } from "react";
import { matchResources } from "../../lib/resources";
import { matchCommands, type Suggestion } from "../../lib/text";
import type { ChatImage, McpPrompt, McpResource } from "../../lib/types";
import { dataURL } from "../../lib/dom";
import { Button } from "../../ui/Button";
import { Listbox } from "../../ui/Listbox";
import { TextArea } from "../../ui/TextInput";
import { Thumbs } from "../../ui/Thumbs";
import { type Attachment, useAttachments } from "./useAttachments";
import styles from "./Composer.module.css";

export interface ComposerHandle {
  focus: () => void;
  set: (text: string) => void;
}

// What was typed and not yet sent, kept while the reader looks at the map.
// A few recent drafts are kept, so base64 attachments from every visited
// session cannot accumulate for the whole lifetime of the tab.
const drafts = new Map<string, { text: string; images: Attachment[] }>();
const MAX_DRAFTS = 8;

function rememberDraft(key: string, draft: { text: string; images: Attachment[] }) {
  if (!draft.text && !draft.images.length) {
    drafts.delete(key);
    return;
  }
  drafts.delete(key);
  drafts.set(key, draft);
  while (drafts.size > MAX_DRAFTS) {
    const oldest = drafts.keys().next().value;
    if (oldest === undefined) break;
    drafts.delete(oldest);
  }
}

// Holds its own text so that typing re-renders nothing else.
export function Composer({
  draftKey,
  handle,
  head,
  chips,
  disabled,
  placeholder,
  prompts,
  skills,
  resources,
  acceptsImages,
  onSubmit,
  onError,
  onCyclePolicy,
  onScroll,
}: {
  draftKey: string;
  handle: Ref<ComposerHandle>;
  // Over the text, and under it.
  head: ReactNode;
  chips: ReactNode;
  disabled: boolean;
  placeholder: string;
  prompts: McpPrompt[];
  skills: { name: string; description: string }[];
  resources: McpResource[];
  acceptsImages: boolean;
  onSubmit: (text: string, images: ChatImage[]) => Promise<boolean>;
  onError: (message: string) => void;
  onCyclePolicy: () => void;
  onScroll: (direction: -1 | 1, small: boolean) => void;
}) {
  const [text, setText] = useState(() => drafts.get(draftKey)?.text ?? "");
  const [images, setImages] = useState<Attachment[]>(() => drafts.get(draftKey)?.images ?? []);
  useEffect(() => rememberDraft(draftKey, { text, images }), [draftKey, text, images]);
  const [index, setIndex] = useState(0);
  const [dismissed, setDismissed] = useState(false);
  const input = useRef<HTMLTextAreaElement>(null);
  const picker = useRef<HTMLInputElement>(null);
  const attach = useAttachments(images, setImages, acceptsImages, onError);

  const change = (value: string) => {
    setText(value);
    setIndex(0);
    setDismissed(false);
  };
  useImperativeHandle(handle, () => ({
    focus: () => input.current?.focus(),
    set: (value) => {
      change(value);
      input.current?.focus();
    },
  }));

  const hash = /(^|\s)#(\S*)$/.exec(text);
  const suggestions = dismissed
    ? []
    : hash
      ? matchResources(resources, hash[2])
      : matchCommands(text, prompts, skills);
  const selected = Math.min(index, suggestions.length - 1);

  const choose = (s: Suggestion) => {
    change(hash ? text.slice(0, hash.index + hash[1].length) + s.insert : s.insert);
    input.current?.focus();
  };

  const submit = (value: string) => {
    if (!value.trim() || disabled) return;
    if (images.length > 0 && !acceptsImages) return onError("This model does not support image input.");
    const attached = images;
    change("");
    setImages([]);
    void onSubmit(
      value,
      attached.map(({ bytes: _, ...image }) => image),
    ).then((ok) => {
      if (ok) return;
      // Give a refused prompt back, unless something new was typed.
      setText((current) => current || value);
      setImages((current) => (current.length ? current : attached));
    });
  };

  return (
    <div
      className={styles.composer}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes("Files")) e.preventDefault();
      }}
      onDrop={(e) => {
        e.preventDefault();
        void attach(e.dataTransfer.files);
      }}
    >
      {suggestions.length > 0 && (
        <Listbox
          className={styles.suggestions}
          label="Suggestions"
          options={suggestions.map((s) => ({ ...s, key: s.insert, detail: s.help }))}
          selected={selected}
          onPick={choose}
        />
      )}
      {images.length > 0 && (
        <Thumbs className={styles.staged}>
          {images.map((image, i) => (
            <figure key={i}>
              <img src={dataURL(image)} alt={image.name} />
              <Button size="sm" aria-label={`Remove image ${i + 1}`} onClick={() => setImages(images.filter((_, n) => n !== i))}>
                remove
              </Button>
            </figure>
          ))}
        </Thumbs>
      )}
      <div className={styles.card}>
        {head}
        <TextArea
          bare
          ref={input}
          autoFocus
          rows={Math.min(10, text.split("\n").length)}
          value={text}
          aria-label="Message"
          placeholder={placeholder}
          onChange={(e) => change(e.target.value)}
          onPaste={(e) => {
            const files = [...e.clipboardData.files].filter((f) => f.type.startsWith("image/"));
            if (!files.length) return;
            e.preventDefault();
            void attach(files);
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (suggestions.length > 0 && !e.altKey) {
              const current = suggestions[selected];
              if (e.key === "ArrowDown") setIndex((selected + 1) % suggestions.length);
              else if (e.key === "ArrowUp") setIndex((selected - 1 + suggestions.length) % suggestions.length);
              else if (e.key === "Escape") setDismissed(true);
              else if (e.key === "Tab" && !e.shiftKey) choose(current);
              else if (e.key === "Enter" && !e.shiftKey) {
                // A fully typed command runs; anything less is completed first.
                if (!hash && suggestions.some((s) => s.insert.trim() === text)) submit(text);
                else choose(current);
              } else if (!e.altKey && !e.ctrlKey) return;
              if (["ArrowDown", "ArrowUp", "Escape", "Tab", "Enter"].includes(e.key)) return e.preventDefault();
            }
            if (e.key === "Tab" && e.shiftKey) {
              e.preventDefault();
              onCyclePolicy();
            } else if (e.key === "Tab") {
              const card = document.querySelector<HTMLElement>("[data-prompt-card]");
              if (!card) return;
              e.preventDefault();
              (card.querySelector<HTMLElement>("input, select") ?? card).focus();
            } else if (e.key === "PageUp" || e.key === "PageDown") {
              e.preventDefault();
              onScroll(e.key === "PageUp" ? -1 : 1, false);
            } else if (e.ctrlKey && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
              e.preventDefault();
              onScroll(e.key === "ArrowUp" ? -1 : 1, true);
            } else if (e.ctrlKey && e.key === "u" && images.length > 0) {
              e.preventDefault();
              change("");
              setImages([]);
            } else if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              submit(text);
            }
          }}
        />
        <div className={styles.chips}>
          {chips}
          <div className={styles.actions}>
            <Button size="sm" onClick={() => picker.current!.click()} disabled={disabled || !acceptsImages} title="Attach image (or paste / drop one)">
              + image
            </Button>
            <Advanced text={text} change={change} />
          </div>
        </div>
        <input
          ref={picker}
          type="file"
          accept="image/png,image/jpeg"
          multiple
          hidden
          onChange={(e) => {
            void attach([...e.target.files!]);
            e.target.value = "";
          }}
        />
      </div>
    </div>
  );
}
