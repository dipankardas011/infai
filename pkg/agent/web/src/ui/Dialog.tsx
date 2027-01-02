import { type ReactNode, useLayoutEffect, useRef } from "react";
import { cx } from "../lib/cx";
import styles from "./Dialog.module.css";

// A native modal dialog: the browser traps focus in it and restores it after.
export function Dialog({
  title,
  drawer,
  testid,
  onClose,
  children,
}: {
  title: string;
  // Full height, against the right edge.
  drawer?: boolean;
  testid?: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    dialog.querySelector<HTMLElement>("[data-autofocus]")?.focus();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      ref={ref}
      role="dialog"
      aria-label={title}
      className={cx(styles.dialog, drawer && styles.drawer)}
      data-testid={testid}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onMouseDown={(e) => {
        if (e.target === ref.current) onClose();
      }}
      // A modal dialog still lets Tab leave for the browser's own controls.
      onKeyDown={(e) => {
        if (e.key !== "Tab") return;
        const stops = [...ref.current!.querySelectorAll<HTMLElement>('button, input, select, textarea, a[href], [tabindex="0"]')].filter(
          (el) => !el.matches(":disabled"),
        );
        const edge = e.shiftKey ? stops[0] : stops.at(-1);
        if (document.activeElement !== edge) return;
        e.preventDefault();
        (e.shiftKey ? stops.at(-1) : stops[0])?.focus();
      }}
    >
      <div className={styles.body}>{children}</div>
    </dialog>
  );
}
