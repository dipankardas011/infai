import { useEffect, useRef, useState } from "react";
import { cx } from "../../lib/cx";
import { copy } from "../../lib/dom";
import { clip, prettyJSON } from "../../lib/format";
import { isTyping } from "../../lib/keys";
import { describeTool, type ToolItem } from "../../lib/notebook";
import { Button } from "../../ui/Button";
import { Dialog } from "../../ui/Dialog";
import { ToolMark } from "../../ui/ToolMark";
import { ToolArgs } from "./ToolArgs";
import styles from "./ToolDrawer.module.css";

export function ToolDrawer({
  tools,
  index,
  onStep,
  onClose,
}: {
  tools: ToolItem[];
  index: number;
  onStep: (id: number) => void;
  onClose: () => void;
}) {
  const tool = tools[index];
  const [raw, setRaw] = useState(false);
  const [copied, setCopied] = useState("");
  const body = useRef<HTMLDivElement>(null);
  const line = describeTool(tool.name, tool.args);
  const status = tool.status ?? "running";

  const step = (by: number) => {
    const next = tools[index + by];
    if (next) onStep(next.id);
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return;
      // The dialog's own cancel only hears trusted key input. preventDefault also
      // keeps this press from arming the turn cancel.
      if (e.key === "Escape") onClose();
      else if (e.key === "j") step(1);
      else if (e.key === "k") step(-1);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });
  useEffect(() => {
    setCopied("");
    body.current!.scrollTop = 0;
  }, [tool.id]);

  return (
    <Dialog title={`${line.verb} ${line.target}`} drawer testid="tool-drawer" onClose={onClose}>
      <header className={styles.head}>
        <div className={styles.title}>
          <ToolMark name={tool.name} status={status} />
          <b>{line.verb}</b>
          <span className={cx((status === "error" || status === "denied") && styles.failed)}>{status}</span>
          <span className={styles.grow} />
          <Button size="sm" onClick={() => step(-1)} disabled={index === 0} aria-label="Previous call">
            ↑ <kbd>k</kbd>
          </Button>
          <span className="dim">
            {index + 1}/{tools.length}
          </span>
          <Button size="sm" onClick={() => step(1)} disabled={index === tools.length - 1} aria-label="Next call">
            ↓ <kbd>j</kbd>
          </Button>
          <Button size="sm" onClick={onClose}>
            Close <kbd>Esc</kbd>
          </Button>
        </div>
        {line.target && <div className={styles.target}>{line.target}</div>}
      </header>
      <div className={styles.scroll} ref={body} tabIndex={0} data-autofocus>
        <section>
          <div className={styles.label}>
            <h3>arguments</h3>
            <Button size="sm" aria-pressed={raw} onClick={() => setRaw(!raw)}>
              raw
            </Button>
          </div>
          {raw ? <pre>{clip(prettyJSON(tool.args))}</pre> : <ToolArgs name={tool.name} args={tool.args} />}
        </section>
        <section>
          <div className={styles.label}>
            <h3>output</h3>
            {!!tool.output && (
              <Button
                size="sm"
                onClick={(e) =>
                  copy(tool.output!, e.currentTarget.parentElement!).then(
                    () => setCopied("copied"),
                    () => setCopied("copy failed"),
                  )
                }
              >
                {copied || "copy"}
              </Button>
            )}
          </div>
          {tool.output === undefined ? (
            <small>{tool.status ? "(no output)" : "still running…"}</small>
          ) : (
            <pre className={cx((status === "error" || status === "denied") && styles.failedOutput)}>{clip(tool.output) || "(no output)"}</pre>
          )}
        </section>
      </div>
    </Dialog>
  );
}
