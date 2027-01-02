import { memo, useState } from "react";
import { cx } from "../../lib/cx";
import type { Block } from "../../lib/notebook";
import { statusLook } from "../../lib/status";
import type { LearningJob } from "../../lib/types";
import { Button } from "../../ui/Button";
import { CopyButton } from "../../ui/CopyButton";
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

function Answer({ text, streaming }: { text: string; streaming: boolean }) {
  return (
    <div className={cx(styles.answer, streaming && styles.streaming)}>
      <Markdown text={text} />
      {!streaming && <CopyButton text={text} what="message" className={styles.copy} />}
    </div>
  );
}

function Reasoning({ text, streaming }: { text: string; streaming: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <aside className={styles.reasoning}>
      <Button variant="plain" aria-expanded={open} onClick={() => setOpen(!open)}>
        <Icon name={open ? "open" : "closed"} /> {streaming ? "thinking…" : "thinking"}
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
      {divider ? (
        <div className={styles.answer}>
          <Markdown text={text.slice(cut).trim()} />
        </div>
      ) : (
        text.slice(cut).trim()
      )}
    </details>
  );
}

export const BlockView = memo(({ block }: { block: Block }) => {
  switch (block.kind) {
    case "report":
      return (
        <details className={cx(styles.report, block.gate === "fail" && styles.fail)}>
          <summary>
            <Icon name="sidecar" /> <b>{block.name}</b> reported back · {statusLook(block.status).word.toLowerCase()}
            {block.gate && (
              <span className={styles.gate}>
                <Icon name={block.gate === "pass" ? "check" : "cross"} /> check {block.gate === "pass" ? "passed" : "failed"}
              </span>
            )}
          </summary>
          <Markdown text={block.body} />
        </details>
      );
    case "assistant":
      return (
        <Answer text={block.text} streaming={block.open} />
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

