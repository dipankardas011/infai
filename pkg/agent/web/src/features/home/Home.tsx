import { useEffect, useRef, useState } from "react";
import { useLocation } from "react-router";
import { deskSlips, type Filter, filterGroups, groupSessions } from "../../lib/home";
import type { Project, SessionSummary } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Notice } from "../../ui/Notice";
import { TextInput } from "../../ui/TextInput";
import { Desk } from "./Desk";
import { GiveWork } from "./GiveWork";
import { Ledger } from "./Ledger";
import { useHomeKeys } from "./useHomeKeys";
import { useSessionActions } from "./useSessionActions";
import styles from "./Home.module.css";

const filters: [Filter, string][] = [
  ["all", "All"],
  ["needs", "Needs you"],
  ["working", "Working"],
  ["closed", "Closed"],
];

export function Home({
  sessions,
  projects,
  ready,
  startDir,
  onChange,
}: {
  sessions: SessionSummary[];
  projects: Project[];
  ready: boolean;
  startDir: string;
  onChange: () => void;
}) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  // Groups closed by hand while searching; not remembered.
  const [shut, setShut] = useState<string[]>([]);
  const search = useRef<HTMLInputElement>(null);
  const { key: visit, state } = useLocation();
  const { error, actions, renameProject } = useSessionActions(onChange);
  useHomeKeys(search);

  const all = groupSessions(sessions, projects);
  const filtering = !!query.trim() || filter !== "all";
  const desk = filtering ? [] : deskSlips(all);

  // Alt+N and Alt+O ask for one of the two boxes.
  useEffect(() => {
    const wanted = (state as { focus?: string } | null)?.focus;
    if (wanted) document.querySelector<HTMLElement>(`[data-testid=${wanted}]`)?.focus();
  }, [visit]);

  return (
    <main className={styles.home}>
      <div className={styles.wrap}>
        <h1>
          Delegate the work. <span>Keep the wheel.</span>
        </h1>
        <GiveWork sessions={sessions} projects={projects} ready={ready} startDir={startDir} onChange={onChange} />
        {desk.length > 0 && <Desk slips={desk} />}
        <div className={styles.filters}>
          <TextInput
            ref={search}
            data-testid="session-search"
            aria-label="Search sessions"
            placeholder="Search sessions  ( / )"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setShut([]);
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") e.currentTarget.blur();
            }}
          />
          {filters.map(([value, text]) => (
            <Button
              key={value}
              data-testid={`filter-${value}`}
              aria-pressed={filter === value}
              onClick={() => {
                setFilter(value);
                setShut([]);
              }}
            >
              {text}
            </Button>
          ))}
        </div>
        {error && <Notice error>{error}</Notice>}
        <Ledger
          all={all}
          groups={filterGroups(all, query, filter)}
          filtering={filtering}
          ready={ready}
          shut={shut}
          setShut={setShut}
          actions={actions}
          renameProject={renameProject}
        />
      </div>
    </main>
  );
}
