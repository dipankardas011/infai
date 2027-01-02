// The session drawn as a transit map: our own SVG for the lines, one button per
// stop for the labels and the keyboard.
import { type KeyboardEvent, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { api } from "../../lib/api";
import { isMarkedClosed } from "../../lib/closed";
import { cx } from "../../lib/cx";
import { isChild } from "../../lib/home";
import { buildMap, type Stop } from "../../lib/map";
import { neighbour } from "../../lib/mapKeys";
import { oneLine } from "../../lib/text";
import type { Project, SessionSummary, TimelineView } from "../../lib/types";
import { confirmDialog } from "../../ui/Ask";
import { Button } from "../../ui/Button";
import { Notice } from "../../ui/Notice";
import { SessionBar } from "../session/SessionBar";
import { Drawing, rowHeight, x } from "./Drawing";
import { Stations } from "./Stations";
import { StopDetail } from "./StopDetail";
import { usePan } from "./usePan";
import styles from "./LineMapPage.module.css";

export function LineMapPage({
  id,
  sessions,
  projects,
}: {
  id: string;
  sessions: SessionSummary[];
  projects: Project[];
}) {
  const [view, setView] = useState<TimelineView>();
  const [error, setError] = useState("");
  const [branched, setBranched] = useState(0);
  const [selected, setSelected] = useState("");
  const [focused, setFocused] = useState("");
  const [fit, setFit] = useState(1);
  const scroller = useRef<HTMLDivElement>(null);
  const pan = usePan(scroller);
  const summary = sessions.find((s) => s.id === id);

  // Reading the timeline never loads the session.
  useEffect(() => {
    let current = true;
    api.timeline(id).then(
      (next) => {
        if (!current) return;
        setView(next);
        setError("");
      },
      (e: Error) => current && setError(e.message),
    );
    return () => {
      current = false;
    };
  }, [id, summary?.updated_at, summary?.status, branched]);

  const map = useMemo(() => view && buildMap({ ...view, events: view.events ?? [] }), [view]);
  const { centres, height } = useMemo(() => {
    let y = 14;
    const centres = (map?.stops ?? []).map((s) => {
      const h = rowHeight[s.kind];
      y += h;
      return y - h / 2;
    });
    return { centres, height: y + 40 };
  }, [map]);

  const meta = view?.meta ?? summary;
  const name = meta?.name || id.slice(-8);
  useEffect(() => {
    document.title = `${name} · line map · infaiw`;
    return () => {
      document.title = "infaiw";
    };
  }, [name]);

  const button = (stop: string) => scroller.current?.querySelector<HTMLButtonElement>(`[data-stop="${stop}"]`);
  // Open at the current head, with the keyboard already on it.
  const head = map?.stops.find((s) => s.head) ?? map?.stops.at(-1);
  const ready = !!map?.stops.length;
  useEffect(() => {
    if (!ready) return;
    const el = button(head!.id);
    el?.scrollIntoView({ block: "center" });
    el?.focus({ preventScroll: true });
  }, [ready]);

  const closedHere = isMarkedClosed(id);
  const child = !!summary && isChild(summary);
  const blocked = child
    ? "Agent sessions cannot branch."
    : !summary?.active || closedHere
      ? "Open the session in the notebook to branch."
      : summary.status !== "idle"
        ? "Wait for the current turn to finish."
        : "";

  const stop = map?.stops.find((s) => s.id === selected);
  // What the notebook can show for a stop: itself, or the request it follows.
  const readable = (from?: Stop) => {
    if (!from?.onMain) return;
    for (let s: Stop | undefined = from; s && s.kind !== "compaction"; s = map!.stops.find((p) => p.id === s!.parent)) {
      if (s.fromEnd !== undefined) return s;
    }
  };
  const target = readable(stop);

  const close = () => {
    setSelected("");
    button(selected)?.focus();
  };
  const branch = async (from: Stop) => {
    const sure = await confirmDialog({
      title: "Branch from here",
      message: `Your next message will continue after "${oneLine(from.title, 90)}". What follows it stays on the map.`,
      action: "Branch",
    });
    if (!sure) return;
    setError("");
    api.branch(id, from.last).then(
      () => {
        setSelected("");
        setBranched((n) => n + 1);
      },
      (e: Error) => setError(e.message),
    );
  };

  const fitView = () => {
    if (fit < 1) return setFit(1);
    setFit(Math.max(0.25, Math.min(1, scroller.current!.clientHeight / height)));
    scroller.current!.scrollTo(0, 0);
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.altKey || e.ctrlKey || e.metaKey || !map) return;
    if (e.key === "Escape" && selected) {
      e.preventDefault();
      return close();
    }
    if (e.key === "f") return fitView();
    const at = map.stops.find((s) => s.id === (e.target as HTMLElement).dataset.stop);
    if (!at) return;
    const next = neighbour(map, at, e.key);
    if (next === null) return;
    e.preventDefault();
    if (!next) return;
    button(next.id)?.focus();
    // An open card follows the keyboard.
    if (selected) setSelected(next.id);
  };

  const lanes = map?.lanes ?? 1;
  const labelX = x(lanes - 1) + 30;
  const branches = new Set(map?.stops.filter((s) => !s.onMain).map((s) => s.lane));
  const roving = map?.stops.some((s) => s.id === focused) ? focused : head?.id;
  const status = summary ? (summary.active ? (summary.status ?? "idle") : "closed") : "connecting";

  return (
    <main onKeyDown={onKeyDown}>
      <SessionBar
        id={id}
        view="map"
        name={name}
        kind={meta?.agent_kind && meta.agent_kind !== "interactive" ? meta.agent_kind.replaceAll("_", " ") : undefined}
        status={status}
        word={status === "closed" ? "not open" : status.replaceAll("_", " ")}
        project={projects.find((p) => p.id === meta?.project_id)?.name ?? "—"}
        cwd={meta?.cwd}
      />
      <div className={styles.tools}>
        <span className={styles.legend}>
          <span>
            <i /> current line
          </span>
          {branches.size > 0 && (
            <span>
              <i className={styles.branch} /> {branches.size === 1 ? "branch" : "branches"}
            </span>
          )}
          {!!map?.spurs.length && (
            <span>
              <i className={styles.side} /> sidecar
            </span>
          )}
        </span>
        <span className={styles.hint}>↑↓ stops · ←→ along a line · Enter opens · drag to pan</span>
        <Button aria-pressed={fit < 1} onClick={fitView} disabled={!ready}>
          {fit < 1 ? "Actual size" : "Fit to view"} <kbd>f</kbd>
        </Button>
      </div>
      {error && (
        <Notice error className={styles.error} role="alert">
          {error}
        </Notice>
      )}
      <div className={styles.body}>
        <div className={styles.scroll} data-scroller ref={scroller} {...pan}>
          {!map && !error && <p className={styles.empty}>Drawing the map…</p>}
          {map && !map.stops.length && (
            <p className={styles.empty}>
              No track laid yet. <Link to={`/sessions/${id}`}>Write the first request</Link>.
            </p>
          )}
          {ready && (
            <div className={cx(styles.canvas, fit < 0.7 && styles.far)} style={{ height, minWidth: labelX + 280, zoom: fit }}>
              <Drawing map={map!} centres={centres} width={labelX} height={height} />
              <Stations map={map!} centres={centres} labelX={labelX} selected={selected} roving={roving} onFocus={setFocused} onSelect={setSelected} />
            </div>
          )}
        </div>
        {stop && <StopDetail id={id} stop={stop} target={target} blocked={blocked} onClose={close} onBranch={(from) => void branch(from)} />}
      </div>
    </main>
  );
}
