import type { ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./Badge.module.css";

export function Tag({ className, children }: { className?: string; children: ReactNode }) {
  return <span className={cx(styles.tag, className)}>{children}</span>;
}

export function Badge({ running, children }: { running?: boolean; children: ReactNode }) {
  return <em className={cx(styles.badge, running && styles.running)}>{children}</em>;
}
