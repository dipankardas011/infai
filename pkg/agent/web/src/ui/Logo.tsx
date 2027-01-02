import { Icon } from "./Icon";
import styles from "./Logo.module.css";

// still: no blinking cursor, where it would distract from reading.
export function Logo({ still }: { still?: boolean }) {
  return (
    <span className={styles.logo}>
      <Icon name="prompt" />
      infaiw<i className={still ? undefined : styles.blink}>_</i>
    </span>
  );
}
