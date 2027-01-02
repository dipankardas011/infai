import type { ReactNode } from "react";
import { cx } from "../lib/cx";
import styles from "./Thumbs.module.css";

// A strip of images; artifacts are shown large.
export function Thumbs({ artifacts, className, children }: { artifacts?: boolean; className?: string; children: ReactNode }) {
  return <div className={cx(styles.thumbs, artifacts && styles.artifacts, className)}>{children}</div>;
}
