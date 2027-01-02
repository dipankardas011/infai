import { useEffect, useState } from "react";
import { cx } from "../lib/cx";
import { copy } from "../lib/dom";
import { Button } from "./Button";
import { Icon } from "./Icon";
import styles from "./CopyButton.module.css";

const icons = { ready: "copy", done: "check", failed: "cross" } as const;

// what: "message", "output": said as "Copy message".
export function CopyButton({ text, what, className }: { text: string; what: string; className?: string }) {
  const [state, setState] = useState<keyof typeof icons>("ready");
  useEffect(() => {
    if (state === "ready") return;
    const timer = setTimeout(() => setState("ready"), 2000);
    return () => clearTimeout(timer);
  }, [state]);
  const label = { ready: `Copy ${what}`, done: "Copied", failed: "Copy failed" }[state];
  return (
    <Button
      variant="plain"
      className={cx(styles.copy, styles[state], className)}
      data-testid={`copy-${what}`}
      aria-label={label}
      title={label}
      onClick={(e) =>
        copy(text, e.currentTarget.parentElement!).then(
          () => setState("done"),
          () => setState("failed"),
        )
      }
    >
      <Icon name={icons[state]} />
    </Button>
  );
}
