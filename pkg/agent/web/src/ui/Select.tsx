import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./Select.module.css";

type Props = Omit<ComponentProps<"select">, "size"> & {
  size?: "sm" | "md";
  // Without a border of its own: inside a Chip.
  bare?: boolean;
};

export function Select({ size = "md", bare, className, ...props }: Props) {
  return <select {...props} className={cx(styles.select, bare ? styles.bare : styles[size], className)} />;
}
