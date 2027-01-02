import type { ComponentProps, ElementType } from "react";
import { cx } from "../lib/cx";
import styles from "./Card.module.css";

type Props = ComponentProps<"form"> & { as?: ElementType };

export function Card({ as: Tag = "div", className, ...props }: Props) {
  return <Tag {...props} className={cx(styles.card, className)} />;
}

// A card that asks something of the reader; the tag says what.
export function PromptCard({ tag = "waiting for you", className, ...props }: Props & { tag?: string }) {
  return <Card {...props} className={cx(styles.prompt, className)} data-prompt-card={tag} />;
}
