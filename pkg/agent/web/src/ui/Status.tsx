import { cx } from "../lib/cx";
import { statusLook } from "../lib/status";
import { Icon } from "./Icon";
import styles from "./Status.module.css";

// live announces changes; only for the session being read.
export function Status({ status, live, className }: { status: string; live?: boolean; className?: string }) {
  const { word, tone, icon } = statusLook(status);
  return (
    <span className={cx(styles.status, styles[tone], live && styles.large, className)} role={live ? "status" : undefined} data-status={status}>
      <Icon name={icon} />
      {word}
    </span>
  );
}
