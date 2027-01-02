import { useRef, useState } from "react";
import { commonFolder, dayOf, type Group, type Row } from "../../lib/home";
import { cx } from "../../lib/cx";
import { Button } from "../../ui/Button";
import { Icon } from "../../ui/Icon";
import { Empty } from "../../ui/Layout";
import { Menu, type MenuItem } from "../../ui/Menu";
import { SessionRow } from "./SessionRow";
import styles from "./Ledger.module.css";

const openKey = "project-groups";

function storedChoices(): Record<string, boolean> {
  try {
    return JSON.parse(localStorage.getItem(openKey) ?? "{}") ?? {};
  } catch {
    return {};
  }
}

// Every session, grouped by project, with the project index beside it.
export function Ledger({
  all,
  groups,
  filtering,
  ready,
  shut,
  setShut,
  actions,
  renameProject,
}: {
  all: Group[];
  // Those of all that match the search.
  groups: Group[];
  filtering: boolean;
  ready: boolean;
  shut: string[];
  setShut: (keys: string[]) => void;
  actions: (row: Row) => MenuItem[];
  renameProject: (group: Group) => void;
}) {
  const [choices, setChoices] = useState(storedChoices);
  const [expanded, setExpanded] = useState<string[]>([]);
  // Groups showing every row rather than the first few.
  const [whole, setWhole] = useState<string[]>([]);

  // Fixed at first sight: a refresh must not move which group is open.
  const newest = useRef("");
  if (ready) newest.current ||= all[0]?.key ?? "";
  const isOpen = (group: Group) => (filtering ? !shut.includes(group.key) : (choices[group.key] ?? group.key === newest.current));

  const toggle = (group: Group) => {
    if (filtering) return setShut(shut.includes(group.key) ? shut.filter((k) => k !== group.key) : [...shut, group.key]);
    const next = { ...choices, [group.key]: !isOpen(group) };
    setChoices(next);
    localStorage.setItem(openKey, JSON.stringify(next));
  };

  const goTo = (group: Group) => {
    if (!isOpen(group)) toggle(group);
    const summary = document.getElementById(`group-${group.key}`)!.querySelector("summary")!;
    summary.focus({ preventScroll: true });
    // Once the group has opened.
    requestAnimationFrame(() => summary.scrollIntoView({ block: "start" }));
  };

  const now = Date.now();

  const ledgerRow = (row: Row, usual: string) => {
    const id = row.session.id;
    const showAgents = row.reveal || expanded.includes(id);
    return (
      <div key={id}>
        <SessionRow session={row.session} depth={0} usual={usual} actions={actions(row)}>
          {row.agents.length > 0 && (
            <Button
              size="sm"
              aria-expanded={showAgents}
              disabled={row.reveal}
              onClick={() => setExpanded(showAgents ? expanded.filter((e) => e !== id) : [...expanded, id])}
            >
              <Icon name="sidecar" /> {row.agents.length} {row.agents.length === 1 ? "agent" : "agents"}
            </Button>
          )}
        </SessionRow>
        {showAgents &&
          row.agents.map((a) => (
            <SessionRow key={a.session.id} session={a.session} depth={a.depth} usual={usual} actions={actions({ session: a.session, agents: [] })} />
          ))}
      </div>
    );
  };

  return (
    <div className={cx(all.length > 1 && styles.indexed)}>
      <div className={styles.ledger}>
        {groups.map((group) => {
          // From all of the group, so a search does not change what is usual.
          const usual = commonFolder(all.find((g) => g.key === group.key)!.rows);
          const capped = !filtering && !whole.includes(group.key);
          const rows = capped ? group.rows.slice(0, 10) : group.rows;
          return (
            <details key={group.key} id={`group-${group.key}`} className={styles.group} data-testid="project-group" open={isOpen(group)}>
              <summary
                onClick={(e) => {
                  e.preventDefault();
                  toggle(group);
                }}
              >
                <span className={styles.title}>{group.name}</span>
                <span className={styles.count}>
                  {group.rows.length} {group.rows.length === 1 ? "session" : "sessions"}
                </span>
                <span className={styles.usual} title={usual}>
                  {usual}
                </span>
                {group.projectId && (
                  <Menu plain className={styles.menu} label={`Actions for project ${group.name}`} items={[{ label: "Rename project", run: () => renameProject(group) }]} />
                )}
              </summary>
              {(["Today", "This week", "Earlier"] as const).map((day) => {
                const dated = rows.filter((row) => dayOf(row.session.updated_at, now) === day);
                return (
                  dated.length > 0 && (
                    <section key={day} aria-label={day}>
                      <h3>{day}</h3>
                      {dated.map((row) => ledgerRow(row, usual))}
                    </section>
                  )
                );
              })}
              {rows.length < group.rows.length && (
                <Button variant="plain" className={styles.showAll} onClick={() => setWhole([...whole, group.key])}>
                  show all {group.rows.length}
                </Button>
              )}
            </details>
          );
        })}
        {ready && groups.length === 0 && <Empty>{filtering ? "No session matches." : "No sessions yet. The first piece of work you give appears here."}</Empty>}
      </div>
      {all.length > 1 && (
        <nav className={styles.index} aria-label="Projects">
          <h2>Projects</h2>
          {groups.map((group) => (
            <Button key={group.key} variant="plain" onClick={() => goTo(group)}>
              <span>{group.name}</span>
              <small>{group.rows.length}</small>
            </Button>
          ))}
        </nav>
      )}
    </div>
  );
}
