import { memo, useState } from "react";
import { cx } from "../../lib/cx";
import { describeTool, firstLine, summarise, type ToolItem } from "../../lib/notebook";
import { exitWords, readOutput } from "../../lib/toolOutput";
import { Badge } from "../../ui/Badge";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { ToolMark } from "../../ui/ToolMark";
import styles from "./ToolFold.module.css";

export const same = <T,>(a: T[], b: T[]) => a.length === b.length && a.every((x, i) => x === b[i]);

function why(tool: ToolItem) {
  const output = readOutput(tool.name, tool.output ?? "");
  return [tool.status === "denied" ? "denied" : exitWords(output).join(", ") || "failed", firstLine(output.text, 120)].filter(Boolean).join(": ");
}

function ToolRow({ tool, onOpen }: { tool: ToolItem; onOpen: (id: number) => void }) {
  const line = describeTool(tool.name, tool.args);
  const status = tool.status ?? "running";
  const failed = status === "error" || status === "denied";
  return (
    <li>
      <Button variant="plain" className={cx(styles.line, failed && styles.failed)} data-testid="tool-line" title={`${line.verb} ${line.target}`} onClick={() => onOpen(tool.id)}>
        <ToolMark name={tool.name} status={status} />
        <span className={styles.what}>
          <b>{line.verb}</b> {line.target}
        </span>
        {line.added !== undefined && !failed && (
          <span className={styles.counts}>
            <i className={styles.plus}>+{line.added}</i> <i className={styles.minus}>−{line.removed}</i>
          </span>
        )}
        {failed && (
          <span className={styles.why}>
            {why(tool)}
          </span>
        )}
      </Button>
    </li>
  );
}

export const Fold = memo(
  ({ tools, onOpen }: { tools: ToolItem[]; onOpen: (id: number) => void }) => {
    const [open, setOpen] = useState(false);
    const s = summarise(tools);
    // What failed or is still running shows without being asked for.
    const shown = open ? tools : tools.filter((t) => t.status !== "success");
    const bad = s.failed > 0 || s.denied > 0;
    return (
      <div className={cx(styles.fold, bad && styles.bad)} data-testid="tool-fold">
        <Button variant="plain" className={styles.head} aria-expanded={open} onClick={() => setOpen(!open)}>
          <span className={styles.caret}><Icon name={open ? "open" : "closed"} /></span>
          <span className={styles.summary}>
            <span>{s.text}</span>
            {(s.added > 0 || s.removed > 0) && (
              <span className={styles.counts}>
                <i className={styles.plus}>+{s.added}</i> <i className={styles.minus}>−{s.removed}</i>
              </span>
            )}
            {s.failed > 0 && <Badge>{s.failed} failed</Badge>}
            {s.denied > 0 && <Badge>{s.denied} denied</Badge>}
            {s.running > 0 && <Badge running>{s.running} running</Badge>}
          </span>
        </Button>
        {shown.length > 0 && (
          <ul>
            {shown.map((tool) => (
              <ToolRow key={tool.id} tool={tool} onOpen={onOpen} />
            ))}
          </ul>
        )}
      </div>
    );
  },
  (a, b) => a.onOpen === b.onOpen && same(a.tools, b.tools),
);

