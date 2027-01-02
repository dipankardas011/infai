import { cx } from "../lib/cx";
import styles from "./Meter.module.css";

// Not <meter>: browsers nest its parts so that fill and track do not line up.
export function Meter({ value, max, label, wide }: { value: number; max: number; label: string; wide?: boolean }) {
  const percent = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0;
  return (
    <span className={cx(styles.meter, wide && styles.wide)} role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(percent)}>
      <span style={{ width: `${percent}%` }} />
    </span>
  );
}
