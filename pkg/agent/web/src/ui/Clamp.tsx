import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { cx } from "../lib/cx";
import { Button } from "./Button";
import { Icon } from "./Icon";
import styles from "./Clamp.module.css";

// Cuts tall content instead of giving it a scrollbar inside a page that has one.
export function Clamp({ height, children }: { height: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const [tall, setTall] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = box.current!;
    const measure = () => setTall((was) => (open ? was : el.scrollHeight > el.clientHeight + 1));
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, [open, children]);
  return (
    <>
      <div ref={box} className={cx(styles.box, tall && !open && styles.cut)} style={open ? undefined : { maxHeight: height }}>
        {children}
      </div>
      {tall && (
        <Button size="sm" className={styles.more} aria-expanded={open} onClick={() => setOpen(!open)}>
          <Icon name={open ? "up" : "down"} /> {open ? "Show less" : "Show all"}
        </Button>
      )}
    </>
  );
}
