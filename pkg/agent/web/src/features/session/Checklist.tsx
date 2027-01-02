import { taskMark } from "../../lib/format";
import type { Task } from "../../lib/types";
import styles from "./Checklist.module.css";

export function Checklist({ tasks }: { tasks: Task[] }) {
  return (
    <ul className={styles.tasks}>
      {tasks.map((t) => (
        <li key={t.title} className={styles[t.status]}>
          {taskMark[t.status]} {t.title}
          {t.description && <small> — {t.description}</small>}
        </li>
      ))}
    </ul>
  );
}

