import type { ReactNode } from "react";
import { Link } from "react-router";
import { cx } from "../../lib/cx";
import { ago, label, statusOf } from "../../lib/home";
import { agentIcon } from "../../lib/icons";
import type { SessionSummary } from "../../lib/types";
import { Icon } from "../../ui/Icon";
import { Menu, type MenuItem } from "../../ui/Menu";
import styles from "./SessionRow.module.css";

// Only a status that asks something of the reader is spelled out.
export const telling = (s: SessionSummary) => {
  const status = statusOf(s);
  return status.tone ? status.text : "";
};

export function SessionRow({
  session: s,
  depth,
  usual,
  actions,
  children,
}: {
  session: SessionSummary;
  depth: number;
  // The group's common folder, not repeated on its rows.
  usual: string;
  actions: MenuItem[];
  children?: ReactNode;
}) {
  const status = statusOf(s);
  return (
    <div className={styles.row} data-testid="session-row" data-session-id={s.id}>
      <span className={cx(styles.mark, styles[status.tone], s.active && styles.open)}>
        <Icon name={agentIcon(s.agent_kind)} />
      </span>
      <span className={styles.who} style={depth ? { paddingLeft: `${depth}rem` } : undefined}>
        <Link className={styles.name} to={`/sessions/${s.id}`} data-session-link>
          {depth > 0 && "└ "}
          {label(s)}
        </Link>
        {s.cwd && s.cwd !== usual && (
          <span className={styles.folder} title={s.cwd}>
            {s.cwd}
          </span>
        )}
      </span>
      <span className={cx(styles.status, styles[status.tone])}>{telling(s)}</span>
      <span className={styles.extra}>{children}</span>
      <span className={styles.model} title={`${s.provider}/${s.model}`}>
        {s.model}
      </span>
      <time dateTime={s.updated_at} title={new Date(s.updated_at).toLocaleString()}>
        {ago(s.updated_at, Date.now())}
      </time>
      <Menu plain className={styles.menu} label={`Actions for ${label(s)}`} items={actions} />
    </div>
  );
}
