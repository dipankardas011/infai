import { memo, useState } from "react";
import { cx } from "../../lib/cx";
import type { Block } from "../../lib/notebook";
import type { LearningJob } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { noticeClass } from "../../ui/Notice";
import { Artifacts } from "./Attached";
import { Markdown } from "./Markdown";
import styles from "./Blocks.module.css";

function Learning({ job }: { job: LearningJob }) {
  const r = job.report;
  return (
    <div className={styles.learning}>
      <b>Learning job</b> {r.kind?.replaceAll("_", " ")}
      {`\n${r.observed ?? ""}`}
      {r.context && `\nContext: ${r.context}`}
      {r.why_it_matters && `\nWhy: ${r.why_it_matters}`}
      {r.principle_hint && `\nPrinciple: ${r.principle_hint}`}
      {!!job.similar?.length && `\nSimilar memories: ${job.similar.map((m) => m.title).join(", ")}`}
      {!!job.similar_experiences?.length && `\nSimilar experiences: ${job.similar_experiences.map((e) => e.summary).join(", ")}`}
    </div>
  );
}

function Reasoning({ text, streaming }: { text: string; streaming: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <aside className={styles.reasoning}>
      <Button variant="plain" aria-expanded={open} onClick={() => setOpen(!open)}>
        {open ? "▾" : "▸"} {streaming ? "thinking…" : "thinking"}
      </Button>
      {!open && streaming && <span className={styles.tail}>{text.slice(-110).replace(/\s+/g, " ")}</span>}
      {open && <div className={styles.thought}>{text}</div>}
    </aside>
  );
}

// A notice of several lines (a compaction summary) folds under its first one;
// errors stay open.
function Notice({ level, text }: { level: "info" | "error"; text: string }) {
  const cut = text.indexOf("\n");
  const divider = text.startsWith("Context compacted") || text.startsWith("Compacting context");
  const className = cx(noticeClass(level === "error"), divider && styles.divider);
  if (cut < 0 || level === "error") return <div className={className}>{text}</div>;
  return (
    <details className={className}>
      <summary>{text.slice(0, cut)}</summary>
      {text.slice(cut).trim()}
    </details>
  );
}

export const BlockView = memo(({ block }: { block: Block }) => {
  switch (block.kind) {
    case "report":
      return (
        <details className={cx(styles.report, block.gate === "fail" && styles.fail)}>
          <summary>
            <Icon name="sidecar" /> <b>{block.name}</b> reported back · {block.status.replaceAll("_", " ")}
            {block.gate && <span className={styles.gate}>{block.gate === "pass" ? "✓ check passed" : "✕ check failed"}</span>}
          </summary>
          <Markdown text={block.body} />
        </details>
      );
    case "assistant":
      return (
        <div className={cx(styles.answer, block.open && styles.streaming)}>
          <Markdown text={block.text} />
        </div>
      );
    case "reasoning":
      return <Reasoning text={block.text} streaming={block.open} />;
    case "artifacts":
      return <Artifacts artifacts={block.artifacts} />;
    case "learning":
      return <Learning job={block.job} />;
    case "notice":
      return <Notice level={block.level} text={block.text} />;
  }
});

