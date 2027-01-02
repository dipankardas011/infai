import { useEffect, useEffectEvent, useRef, useState } from "react";
import { defaultKeymap, history } from "@codemirror/commands";
import { markdown } from "@codemirror/lang-markdown";
import { syntaxHighlighting } from "@codemirror/language";
import { languages } from "@codemirror/language-data";
import { drawSelection, EditorView, highlightActiveLine, highlightActiveLineGutter, keymap, lineNumbers } from "@codemirror/view";
import { classHighlighter } from "@lezer/highlight";
import { Button } from "./Button";
import { Vim, type PromptKind, type VimMode } from "./vim";
import styles from "./VimEditor.module.css";

export default function VimEditor({ initial, change, close }: {
  initial: string;
  change: (value: string) => void;
  close: () => void;
}) {
  const host = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const vimRef = useRef<Vim | null>(null);
  const promptRef = useRef<HTMLInputElement>(null);
  const noticeTimer = useRef<number | undefined>(undefined);
  const update = useEffectEvent(change);
  const [mode, setMode] = useState<VimMode>("normal");
  const [position, setPosition] = useState("1:1");
  const [prompt, setPrompt] = useState<{ kind: PromptKind; value: string } | null>(null);
  const [notice, setNotice] = useState("");
  const promptOpen = prompt !== null;

  useEffect(() => () => window.clearTimeout(noticeTimer.current), []);
  useEffect(() => {
    if (!promptOpen) return;
    promptRef.current?.focus();
  }, [promptOpen]);

  useEffect(() => {
    const vim = new Vim({
      mode: setMode,
      prompt: (kind) => setPrompt({ kind, value: "" }),
      close,
      notice: (text) => {
        setNotice(text);
        window.clearTimeout(noticeTimer.current);
        noticeTimer.current = window.setTimeout(() => setNotice(""), 3000);
      },
    });
    vimRef.current = vim;
    const view = new EditorView({
      parent: host.current!,
      doc: initial,
      extensions: [
        vim.extension, history(), keymap.of(defaultKeymap),
        markdown({ codeLanguages: languages }), syntaxHighlighting(classHighlighter),
        lineNumbers(), highlightActiveLineGutter(), drawSelection(), highlightActiveLine(), EditorView.lineWrapping,
        EditorView.theme({}, { dark: true }),
        EditorView.contentAttributes.of({ "aria-label": "Draft (Vim)" }),
        EditorView.updateListener.of((event) => {
          const { doc, selection } = event.state;
          if (event.docChanged) update(doc.toString());
          if (event.docChanged || event.selectionSet) {
            const head = selection.main.head;
            const line = doc.lineAt(head);
            setPosition(`${line.number}:${head - line.from + 1}`);
          }
        }),
      ],
    });
    viewRef.current = view;
    const detach = vim.attach(view);
    view.focus();
    return () => {
      detach();
      view.destroy();
      viewRef.current = null;
      vimRef.current = null;
    };
  }, []);

  const focusEditor = () => requestAnimationFrame(() => viewRef.current?.focus());
  const cancelPrompt = () => {
    setPrompt(null);
    focusEditor();
  };
  const submitPrompt = () => {
    if (!prompt) return;
    const { kind, value } = prompt;
    setPrompt(null);
    vimRef.current?.submit(kind, value);
    focusEditor();
  };

  return (
    <div className={styles.editor} data-mode={mode}>
      <div ref={host} className={styles.buffer} />
      {prompt && (
        <form
          className={styles.prompt}
          onSubmit={(e) => {
            e.preventDefault();
            submitPrompt();
          }}
        >
          <span>{prompt.kind}</span>
          <input
            ref={promptRef}
            value={prompt.value}
            aria-label={prompt.kind === ":" ? "Command" : "Search"}
            spellCheck={false}
            onChange={(e) => setPrompt({ ...prompt, value: e.target.value })}
            onKeyDown={(e) => {
              if (e.key !== "Escape") return;
              e.preventDefault();
              e.stopPropagation();
              cancelPrompt();
            }}
          />
        </form>
      )}
      <div className={styles.status}>
        <b>{mode}</b>
        <span>draft.md</span>
        <span>{position}</span>
        <Button variant="plain" onClick={close} title="Return to draft without sending">Done</Button>
      </div>
      <div className={styles.hint}>{notice || "i insert · Esc normal · :wq return to draft"}</div>
    </div>
  );
}
