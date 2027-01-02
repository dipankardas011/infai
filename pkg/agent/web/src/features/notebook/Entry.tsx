import { memo, type ReactNode, useMemo, useState } from "react";
import { cx } from "../../lib/cx";
import { type Block, type Entry, groupRows, type Row, type UserItem } from "../../lib/notebook";
import { oneLine } from "../../lib/text";
import { Button } from "../../ui/Button";
import { Images, Recall } from "./Attached";
import { BlockView } from "./Blocks";
import { Fold, same } from "./ToolFold";
import styles from "./Entry.module.css";

const RowView = memo(
  ({ row, onOpen }: { row: Row; onOpen: (id: number) => void }) => {
    const blocks = (list: Block[]) =>
      list.length > 0 && (
        <div className={styles.prose}>
          {list.map((block) => (
            <BlockView key={block.id} block={block} />
          ))}
        </div>
      );
    return (
      <div className={cx(styles.row, styles.step, row.tools.length > 0 && styles.withTools, row.after.length > 0 && styles.split)}>
        {blocks(row.before)}
        {row.tools.length > 0 && (
          <div className={styles.margin}>
            <Fold tools={row.tools} onOpen={onOpen} />
          </div>
        )}
        {blocks(row.after)}
      </div>
    );
  },
  (a, b) => a.onOpen === b.onOpen && same(a.row.before, b.row.before) && same(a.row.tools, b.row.tools) && same(a.row.after, b.row.after),
);

function Request({ text, children }: { text: string; children?: ReactNode }) {
  const long = text.length > 480 || text.split("\n").length > 8;
  const [open, setOpen] = useState(false);
  return (
    <div className={styles.request}>
      <h2 className={long && !open ? styles.clamped : undefined}>{text}</h2>
      {long && (
        <Button variant="plain" className={styles.expand} aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? "show less" : "show all"}
        </Button>
      )}
      {children}
    </div>
  );
}

function RequestOf({ user }: { user: UserItem }) {
  return (
    <Request text={user.text}>
      {user.attached ? <Images images={user.attached} /> : user.images > 0 && <small> [{user.images} image(s)]</small>}
      {user.recall && user.recall.memories?.length > 0 && <Recall recall={user.recall} />}
    </Request>
  );
}

export const EntryView = memo(
  ({ entry, onOpen }: { entry: Entry; onOpen: (id: number) => void }) => {
    const rows = useMemo(() => groupRows(entry.items), [entry]);
    return (
      <section className={styles.entry} data-testid="notebook-entry" data-entry={entry.key} aria-label={entry.n ? `Request ${entry.n}` : "Before the first request"}>
        {entry.user && (
          <div className={cx(styles.row, styles.head)}>
            <span className={styles.number} aria-hidden="true">
              §{entry.n}
            </span>
            <RequestOf user={entry.user} />
          </div>
        )}
        {rows.map((row) => (
          <RowView key={row.key} row={row} onOpen={onOpen} />
        ))}
      </section>
    );
  },
  (a, b) => a.onOpen === b.onOpen && a.entry.n === b.entry.n && a.entry.user === b.entry.user && same(a.entry.items, b.entry.items),
);

// Sent, and not yet taken up by the server.
export function QueuedEntry({ text, n }: { text: string; n: number }) {
  return (
    <section className={cx(styles.entry, styles.queued)}>
      <div className={cx(styles.row, styles.head)}>
        <span className={styles.number} aria-hidden="true">
          §{n}
        </span>
        <div className={styles.request}>
          <h2 className={styles.clamped}>{oneLine(text, 400)}</h2>
          <small>queued</small>
        </div>
      </div>
    </section>
  );
}

// The mark of a turn that has not written anything yet.
export function Working() {
  return (
    <div className={styles.row}>
      <div className={styles.working}>working</div>
    </div>
  );
}
