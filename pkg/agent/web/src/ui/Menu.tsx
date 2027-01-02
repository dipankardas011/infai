import { useEffect, useRef, useState } from "react";
import { cx } from "../lib/cx";
import type { IconName } from "../lib/icons";
import { Button } from "./Button";
import { Icon } from "./Icon";
import styles from "./Menu.module.css";

export interface MenuItem {
  label: string;
  hint?: string;
  run: () => void;
  disabled?: boolean;
  danger?: boolean;
}

// A button and the list of actions it opens.
export function Menu({
  label,
  items,
  plain,
  icon = "more",
  testid,
  className,
}: {
  label: string;
  items: MenuItem[];
  // The trigger has no box: rows of a list.
  plain?: boolean;
  icon?: IconName;
  testid?: string;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLSpanElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const enabled = () => [...root.current!.querySelectorAll<HTMLButtonElement>("[role=menuitem]:not(:disabled)")];

  useEffect(() => {
    if (!open) return;
    enabled()[0]?.focus();
    const outside = (e: Event) => {
      if (!root.current!.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("focusin", outside);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("focusin", outside);
    };
  }, [open]);

  const dismiss = () => {
    setOpen(false);
    trigger.current!.focus();
  };

  return (
    <span
      className={cx(styles.menu, className)}
      data-testid={testid}
      ref={root}
      // Inside a summary, a click must not open or close the group.
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
      onKeyDown={(e) => {
        if (!open) return;
        const all = enabled();
        const at = all.indexOf(document.activeElement as HTMLButtonElement);
        // preventDefault also keeps Esc from arming the turn cancel.
        if (e.key === "Escape") dismiss();
        else if (e.key === "ArrowDown") all[(at + 1) % all.length]?.focus();
        else if (e.key === "ArrowUp") all[(at - 1 + all.length) % all.length]?.focus();
        else if (e.key === "Tab") return setOpen(false);
        else return;
        e.preventDefault();
      }}
    >
      <Button
        ref={trigger}
        variant={plain ? "plain" : "default"}
        size="sm"
        className={styles.trigger}
        aria-label={label}
        title={label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <Icon name={icon} />
      </Button>
      {open && (
        <span className={styles.list} role="menu">
          {items.map((item) => (
            <Button
              key={item.label}
              variant="plain"
              role="menuitem"
              className={cx(styles.item, item.danger && styles.danger)}
              disabled={item.disabled}
              onClick={() => {
                // A dialog gives focus back to what had it.
                dismiss();
                item.run();
              }}
            >
              <span>{item.label}</span>
              {item.hint && <kbd>{item.hint}</kbd>}
            </Button>
          ))}
        </span>
      )}
    </span>
  );
}
