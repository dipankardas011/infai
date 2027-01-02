import { Link } from "react-router";
import { agentIcon } from "../../lib/icons";
import { Tag } from "../../ui/Badge";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { Logo } from "../../ui/Logo";
import { Menu, type MenuItem } from "../../ui/Menu";
import { Status } from "../../ui/Status";
import { ViewSwitch } from "./ViewSwitch";
import styles from "./SessionBar.module.css";

export function SessionBar({
  id,
  view = "notebook",
  name,
  kind,
  status,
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
  parent?: { id: string; name: string };
  project: string;
  cwd?: string;
  onStop?: () => void;
  items?: MenuItem[];
}) {
  return (
    <header className={styles.bar}>
      <Link to="/" className={styles.back} aria-label="All sessions" title="All sessions">
        <Logo still />
      </Link>
      <h1 title={name}>{name}</h1>
      <Status status={status} live className={styles.state} />
      {kind && (
        <Tag className={styles.kind}>
          <Icon name={agentIcon(kind.replaceAll(" ", "_"))} /> {kind}
        </Tag>
      )}
      {parent && (
        <Link to={`/sessions/${parent.id}`} className={styles.parent}>
          <Icon name="parent" /> {parent.name}
        </Link>
      )}
      <span className={styles.project}>{project}</span>
      <span className={styles.path} title={cwd}>
        {cwd}
      </span>
      {onStop && (
        <Button size="sm" variant="danger" className={styles.stop} onClick={onStop}>
          <Icon name="stop" /> Stop <kbd>Esc Esc</kbd>
        </Button>
      )}
      <ViewSwitch id={id} view={view} />
      {items && <Menu label="Session menu" testid="session-menu" className={styles.menu} items={items} />}
    </header>
  );
}
