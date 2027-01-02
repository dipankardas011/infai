import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./Notice.module.css";

export const noticeClass = (error?: boolean) => cx(styles.notice, error && styles.error);

export function Notice({ error, className, ...props }: ComponentProps<"div"> & { error?: boolean }) {
  return <div {...props} className={cx(noticeClass(error), className)} />;
}
