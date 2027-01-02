import type { ComponentProps, ElementType } from "react";
import { cx } from "../lib/cx";
import styles from "./Layout.module.css";

// A row of buttons and what belongs beside them.
export function Actions({ as: Tag = "div", className, ...props }: ComponentProps<"form"> & { as?: ElementType }) {
  return <Tag {...props} className={cx(styles.actions, className)} />;
}

export function Empty({ className, ...props }: ComponentProps<"p">) {
  return <p {...props} className={cx(styles.empty, className)} />;
}

export function Rows({ className, ...props }: ComponentProps<"ul">) {
  return <ul {...props} className={cx(styles.rows, className)} />;
}

// The growing part of a row; its <small> lines stack under it.
export function RowText({ className, ...props }: ComponentProps<"div">) {
  return <div {...props} className={cx(styles.rowText, className)} />;
}
