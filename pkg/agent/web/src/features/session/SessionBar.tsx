import { Link } from "react-router";
import { cx } from "../../lib/cx";
import { agentIcon } from "../../lib/icons";
import { Tag } from "../../ui/Badge";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { Menu, type MenuItem } from "../../ui/Menu";
import { ViewSwitch } from "./ViewSwitch";
import styles from "./SessionBar.module.css";

export function SessionBar({
  id,
  view = "notebook",
  name,
  kind,
  status,
  word,
  parent,
  project,
  cwd,
  onStop,
  items,
}: {
  id: string;
  view?: "notebook" | "map";
  name: string;
  kind?: string;
  status: string;
  word: string;
  parent?: { id: string; name: string };
  project: string;
  cwd?: string;
  onStop?: () => void;
  items?: MenuItem[];
}) {
  return (
    <header className={styles.bar}>
      <Link to="/" className={styles.back} aria-label="Sessions">
        ← <span>Sessions</span>
      </Link>
      <h1 title={name}>{name}</h1>
      <span className={cx(styles.state, styles[status])} role="status">
        <i />
        {word}
      </span>
      {kind && (
        <Tag className={styles.kind}>
          <Icon name={agentIcon(kind.replaceAll(" ", "_"))} /> {kind}
        </Tag>
      )}
      {parent && (
        <Link to={`/sessions/${parent.id}`} className={styles.parent}>
          ↖ {parent.name}
        </Link>
      )}
      <span className={styles.project}>{project}</span>
      <span className={styles.path} title={cwd}>
        {cwd}
      </span>
      {onStop && (
        <Button size="sm" variant="danger" className={styles.stop} onClick={onStop}>
          ■ Stop <kbd>Esc Esc</kbd>
        </Button>
      )}
      <ViewSwitch id={id} view={view} />
      {items && <Menu label="Session menu" testid="session-menu" className={styles.menu} items={items} />}
    </header>
  );
}
