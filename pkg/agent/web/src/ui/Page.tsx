import type { ReactNode } from "react";
import styles from "./Page.module.css";

// A settings page: one header, cards on the desk.
export function Page({ title, about, children }: { title: string; about: ReactNode; children: ReactNode }) {
  return (
    <main className={styles.page}>
      <header className={styles.head}>
        <h1>{title}</h1>
        <p>{about}</p>
      </header>
      {children}
    </main>
  );
}
