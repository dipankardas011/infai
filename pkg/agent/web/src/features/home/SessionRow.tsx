import type { CSSProperties, ReactNode } from "react";
import { Link } from "react-router";
import { cx } from "../../lib/cx";
import { ago, label, statusOf } from "../../lib/home";
import { agentIcon, kindName } from "../../lib/icons";
import type { SessionSummary } from "../../lib/types";
import { Icon } from "../../ui/Icon";
import { Menu, type MenuItem } from "../../ui/Menu";
import { Status } from "../../ui/Status";
import styles from "./SessionRow.module.css";

export function SessionRow({
  session: s,
  depth,
  usual,
  actions,
  children,
}: {
  session: SessionSummary;
  // How many callers it is under.
  depth: number;
  // The group's common folder, not repeated on its rows.
  usual: string;
  actions: MenuItem[];
  children?: ReactNode;
}) {
  return (
    <div className={cx(styles.row, depth > 0 && styles.nested)} style={{ "--depth": depth } as CSSProperties} data-testid="session-row" data-session-id={s.id}>
      <span className={cx(styles.mark, s.active && styles.open)}>
        <Icon name={agentIcon(s.agent_kind)} />
      </span>
      <span className={styles.who}>
        <Link className={styles.name} to={`/sessions/${s.id}`} data-session-link>
          {label(s)}
        </Link>
        {s.cwd && s.cwd !== usual && (
          <span className={styles.folder} title={s.cwd}>
            {s.cwd}
          </span>
        )}
      </span>
      <span className={styles.meta}>
        <span className={styles.kind}>{kindName(s.agent_kind)}</span>
        <span className={styles.status}>
          <Status status={statusOf(s)} />
        </span>
        <span className={styles.extra}>{children}</span>
      </span>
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
