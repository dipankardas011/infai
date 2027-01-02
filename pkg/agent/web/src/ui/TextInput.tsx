import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./TextInput.module.css";

// bare: without a border of its own, inside a Chip or a card that has one.
type InputProps = Omit<ComponentProps<"input">, "size"> & { size?: "sm" | "md"; bare?: boolean };

export function TextInput({ size = "md", bare, className, ...props }: InputProps) {
  return <input {...props} className={cx(styles.input, bare ? styles.bare : cx(styles.boxed, styles[size]), className)} />;
}

export function TextArea({ bare, className, ...props }: ComponentProps<"textarea"> & { bare?: boolean }) {
  return <textarea {...props} className={cx(styles.input, styles.area, bare ? styles.bareArea : styles.boxed, className)} />;
}
