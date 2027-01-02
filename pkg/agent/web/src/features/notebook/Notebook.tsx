// The transcript as a notebook page. Entries, rows and folds are memoized on
// the identity of their items, so a token redraws only the block it lands in.
import { type ReactNode, type Ref, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from "react";
import { groupEntries } from "../../lib/notebook";
import type { Item, Pending } from "../../lib/timeline";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { EntryView, QueuedEntry, Working } from "./Entry";
import { Outline } from "./Outline";
import styles from "./Notebook.module.css";

export interface NotebookHandle {
  // In screens, or in lines of about 3rem when small.
  scroll: (direction: -1 | 1, small: boolean) => void;
  // Brings one entry to the top of the page.
  show: (entry: number) => void;
}

export function Notebook({
  items,
  pending,
  running,
  handle,
  blank,
  rail,
  dock,
  onOpen,
}: {
  items: Item[];
  pending: Pending[];
  running: boolean;
  handle: Ref<NotebookHandle>;
  // What the page says before anything is written on it.
  blank: ReactNode;
  rail: ReactNode;
  dock: ReactNode;
  onOpen: (id: number) => void;
}) {
  const scroller = useRef<HTMLDivElement>(null);
  const stream = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const [detached, setDetached] = useState(false);
  const entries = useMemo(() => groupEntries(items), [items]);
  const requests = entries.filter((e) => e.n).length;
  const last = items[items.length - 1];
  const streaming = !!last && "open" in last && last.open;

  const toBottom = () => {
    const el = scroller.current!;
    el.scrollTop = el.scrollHeight;
  };
  const follow = () => {
    following.current = true;
    setDetached(false);
    toBottom();
  };
  const measure = () => {
    const el = scroller.current!;
    following.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
    setDetached(!following.current);
  };

  useImperativeHandle(handle, () => ({
    scroll: (direction, small) => {
      const el = scroller.current!;
      el.scrollBy(0, direction * (small ? 48 : el.clientHeight));
    },
    show: (entry) => {
      following.current = false;
      scroller.current!.querySelector(`[data-entry="${entry}"]`)?.scrollIntoView({ block: "start" });
      measure();
    },
  }));
  useLayoutEffect(() => {
    if (following.current) toBottom();
  });
  // Images, folds and the dock change height without this component rendering.
  useLayoutEffect(() => {
    const observer = new ResizeObserver(() => (following.current ? toBottom() : measure()));
    observer.observe(stream.current!);
    observer.observe(scroller.current!);
    return () => observer.disconnect();
  }, []);
  // A reader who sends a prompt wants to see it.
  useLayoutEffect(() => {
    if (pending.length > 0) follow();
  }, [pending.length]);

  return (
    <div className={styles.body}>
      <div className={styles.scroll} data-scroller ref={scroller} onScroll={measure}>
        <div className={styles.grid}>
          <Outline entries={entries} scroller={scroller}>
            {rail}
          </Outline>
          <div
            className={styles.stream}
            ref={stream}
            // Opening something to read it must not be scrolled away from.
            onClickCapture={(e) => {
              if ((e.target as Element).closest("[data-paper] [aria-expanded], [data-paper] summary")) following.current = false;
            }}
          >
            <div className={styles.paper} data-paper>
              {!entries.length && !pending.length && <div className={styles.blank}>{blank}</div>}
              {entries.map((entry) => (
                <EntryView key={entry.key} entry={entry} onOpen={onOpen} />
              ))}
              {pending.map((p, i) => (
                <QueuedEntry key={p.clientMessageId} text={p.text} n={requests + i + 1} />
              ))}
              {running && !streaming && <Working />}
            </div>
            <div className={styles.dock}>
              {detached && (
                <Button size="sm" className={styles.jump} onClick={follow}>
                  <Icon name="down" /> latest
                </Button>
              )}
              {dock}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
