import type { ComponentProps } from "react";
import { cx } from "../lib/cx";
import styles from "./Button.module.css";

export type ButtonProps = ComponentProps<"button"> & {
  // plain has no border and no fixed height: list rows, menu items, disclosures.
  variant?: "default" | "primary" | "danger" | "plain";
  size?: "sm" | "md";
};

export function Button({ variant = "default", size = "md", type = "button", className, ...props }: ButtonProps) {
  const look = variant === "plain" ? styles.plain : cx(styles.boxed, styles[variant], styles[size]);
  return <button {...props} type={type} className={cx(look, className)} />;
}
