import { taskIcon } from "../../lib/icons";
import type { Task } from "../../lib/types";
import { Icon } from "../../ui/Icon";
import styles from "./Checklist.module.css";

export function Checklist({ tasks }: { tasks: Task[] }) {
  return (
    <ul className={styles.tasks}>
      {tasks.map((t) => (
        <li key={t.title} className={styles[t.status]}>
          <Icon name={taskIcon[t.status]} />
          <span>
            {t.title}
            {t.description && <small> — {t.description}</small>}
          </span>
        </li>
      ))}
    </ul>
  );
}

