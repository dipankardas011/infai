import type { ReactNode } from "react";
import styles from "./Field.module.css";

// A labelled control of a form.
export function Field({ label, children }: { label: ReactNode; children: ReactNode }) {
  return (
    <label className={styles.field}>
      <span>{label}</span>
      {children}
    </label>
  );
}

export function CheckField({ name, children }: { name: string; children: ReactNode }) {
  return (
    <label className={styles.check}>
      <input type="checkbox" name={name} /> {children}
    </label>
  );
}
