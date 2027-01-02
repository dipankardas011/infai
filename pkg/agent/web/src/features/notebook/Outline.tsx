import { type ReactNode, type RefObject, useEffect, useRef, useState } from "react";
import type { Entry } from "../../lib/notebook";
import { oneLine } from "../../lib/text";
import { Button } from "../../ui/Button";
import styles from "./Outline.module.css";

// How far below the top of the page an entry still counts as the one being read.
const readingLine = 120;

// One line per request. It follows the scroll by itself, so that scrolling
// redraws nothing else.
export function Outline({ entries, scroller, children }: { entries: Entry[]; scroller: RefObject<HTMLDivElement | null>; children: ReactNode }) {
  const requests = entries.filter((e) => e.user);
  const [current, setCurrent] = useState(0);
  // A jump near the end cannot bring its entry to the top; keep it current anyway.
  const pinned = useRef<{ key: number; top: number }>(undefined);
  const list = useRef<HTMLOListElement>(null);

  const entryAt = (key: number) => scroller.current!.querySelector<HTMLElement>(`[data-entry="${key}"]`)!;
  const offset = (key: number) => entryAt(key).getBoundingClientRect().top - scroller.current!.getBoundingClientRect().top;

  const locate = () => {
    const el = scroller.current!;
    if (pinned.current && Math.abs(el.scrollTop - pinned.current.top) < 2) return setCurrent(pinned.current.key);
    pinned.current = undefined;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 40) return setCurrent(requests.at(-1)?.key ?? 0);
    let found = requests[0]?.key ?? 0;
    for (const entry of requests) {
      if (offset(entry.key) > readingLine) break;
      found = entry.key;
    }
    setCurrent(found);
  };

  const jump = (key: number) => {
    entryAt(key).scrollIntoView({ block: "start" });
    pinned.current = { key, top: scroller.current!.scrollTop };
    setCurrent(key);
  };

  useEffect(() => {
    let frame = 0;
    const onScroll = () => {
      frame ||= requestAnimationFrame(() => {
        frame = 0;
        locate();
      });
    };
    const el = scroller.current!;
    el.addEventListener("scroll", onScroll, { passive: true });
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || e.defaultPrevented || document.querySelector("[role=dialog]")) return;
      if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
      e.preventDefault();
      const at = requests.findIndex((r) => r.key === current);
      if (at < 0) return;
      // Up from the middle of a long entry goes to its start first.
      const next = e.key === "ArrowDown" ? at + 1 : offset(current) < -40 ? at : at - 1;
      if (requests[next]) jump(requests[next].key);
    };
    window.addEventListener("keydown", onKey);
    return () => {
      cancelAnimationFrame(frame);
      el.removeEventListener("scroll", onScroll);
      window.removeEventListener("keydown", onKey);
    };
  });
  useEffect(locate, [requests.length]);
  useEffect(() => {
    const item = list.current?.querySelector<HTMLElement>("[aria-current]");
    const box = list.current;
    if (!item || !box) return;
    // scrollIntoView would move the page as well.
    if (item.offsetTop < box.scrollTop) box.scrollTop = item.offsetTop;
    else if (item.offsetTop + item.offsetHeight > box.scrollTop + box.clientHeight) box.scrollTop = item.offsetTop + item.offsetHeight - box.clientHeight;
  }, [current]);

  return (
    <nav className={styles.outline} data-testid="outline" aria-label="Outline">
      {requests.length > 0 && (
        <ol ref={list}>
          {requests.map((entry) => (
            <li key={entry.key}>
              <Button variant="plain" aria-current={entry.key === current ? "location" : undefined} title={oneLine(entry.user!.text)} onClick={() => jump(entry.key)}>
                <span>§{entry.n}</span>
                {oneLine(entry.user!.text, 90)}
              </Button>
            </li>
          ))}
        </ol>
      )}
      {children}
    </nav>
  );
}
