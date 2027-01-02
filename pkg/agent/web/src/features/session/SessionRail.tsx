import { Link } from "react-router";
import { taskMark } from "../../lib/format";
import { agentIcon } from "../../lib/icons";
import type { SessionStatus, Task } from "../../lib/types";
import { Icon } from "../../ui/Icon";
import { Checklist } from "./Checklist";
import styles from "./SessionRail.module.css";

interface Agent {
  id: string;
  name?: string;
  agent_kind?: string;
  status?: SessionStatus;
}

const done = (tasks: Task[]) => tasks.filter((t) => t.status === "completed").length;

function Progress({ tasks }: { tasks: Task[] }) {
  return (
    <>
      <progress className={styles.progress} max={tasks.length} value={done(tasks)} aria-label="tasks done" />
      <Checklist tasks={tasks} />
    </>
  );
}

function Agents({ agents }: { agents: Agent[] }) {
  return (
    <ul className={styles.agents}>
      {agents.map((c) => (
        <li key={c.id}>
          <Link to={`/sessions/${c.id}`} className={styles.agent}>
            <Icon name={agentIcon(c.agent_kind)} />
            <span>{c.name || c.agent_kind}</span>
            <small>{c.status?.replaceAll("_", " ") ?? "saved"}</small>
          </Link>
        </li>
      ))}
    </ul>
  );
}

// Beside the outline on a wide window.
export function SessionRail({ tasks, agents }: { tasks: Task[]; agents: Agent[] }) {
  return (
    <>
      {tasks.length > 0 && (
        <section className={styles.section}>
          <h3>
            Tasks {done(tasks)}/{tasks.length}
          </h3>
          <Progress tasks={tasks} />
        </section>
      )}
      {agents.length > 0 && (
        <section className={styles.section}>
          <h3>Agents</h3>
          <Agents agents={agents} />
        </section>
      )}
    </>
  );
}

// The same, folded into the dock on a narrow one.
export function SessionStrip({ tasks, agents }: { tasks: Task[]; agents: Agent[] }) {
  if (!tasks.length && !agents.length) return null;
  const current = tasks.find((t) => t.status === "in_progress");
  return (
    <div className={styles.strip}>
      {tasks.length > 0 && (
        <details>
          <summary>
            tasks {done(tasks)}/{tasks.length}
            {current && ` · ${taskMark.in_progress} ${current.title}`}
          </summary>
          <Progress tasks={tasks} />
        </details>
      )}
      {agents.length > 0 && <Agents agents={agents} />}
    </div>
  );
}
