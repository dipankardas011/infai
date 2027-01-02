import type { ComponentProps, ElementType } from "react";
import { cx } from "../lib/cx";
import styles from "./Chip.module.css";

type Props = ComponentProps<"label"> & { as?: ElementType; size?: "sm" | "md" };

// A boxed name with its bare control: as tall as a button of the same size.
export function Chip({ as: Tag = "label", size = "sm", className, ...props }: Props) {
  return <Tag {...props} className={cx(styles.chip, styles[size], className)} />;
}
