import { cx } from "../../lib/cx";
import type { LineMap, Stop } from "../../lib/map";
import { oneLine } from "../../lib/text";
import { Button } from "../../ui/Button";
import { rowHeight } from "./Drawing";
import styles from "./Stations.module.css";

export const kindName = { station: "Request", run: "Work", sidecar: "Sidecar answer", compaction: "Compaction" };

function Label({ stop }: { stop: Stop }) {
  const here = stop.head && <em className={styles.hereTag}>you are here</em>;
  if (stop.kind === "station")
    return (
      <>
        <b>§{stop.n}</b>
        <span className={styles.title}>{stop.title || "(no text)"}</span>
        {here}
      </>
    );
  return (
    <>
      <span className={styles.title}>
        {stop.title}
        {stop.text && <i> — {oneLine(stop.text, 120)}</i>}
      </span>
      {stop.gate && <em className={cx(styles.gateTag, stop.gate === "fail" && styles.fail)}>check {stop.gate === "pass" ? "passed" : "failed"}</em>}
      {here}
    </>
  );
}

// One button per stop: the labels, and the keyboard.
export function Stations({
  map,
  centres,
  labelX,
  selected,
  roving,
  onFocus,
  onSelect,
}: {
  map: LineMap;
  centres: number[];
  labelX: number;
  selected: string;
  roving?: string;
  onFocus: (id: string) => void;
  onSelect: (id: string) => void;
}) {
  return map.stops.map((s) => (
    <Button
      key={s.id}
      variant="plain"
      className={cx(styles.row, styles[s.kind], !s.onMain && styles.off)}
      data-testid="map-station"
      data-kind={s.kind}
      data-stop={s.id}
      aria-label={`${kindName[s.kind]}${s.n ? ` ${s.n}` : ""}: ${s.title}${s.onMain ? "" : " (other branch)"}${s.head ? ", current head" : ""}`}
      aria-pressed={s.id === selected}
      tabIndex={s.id === roving ? 0 : -1}
      onFocus={() => onFocus(s.id)}
      onClick={() => onSelect(s.id)}
      style={{ top: centres[s.row] - rowHeight[s.kind] / 2, height: rowHeight[s.kind], paddingLeft: labelX }}
    >
      <Label stop={s} />
    </Button>
  ));
}
