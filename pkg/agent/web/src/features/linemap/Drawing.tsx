import { cx as classes } from "../../lib/cx";
import type { LineMap } from "../../lib/map";
import styles from "./Drawing.module.css";

export const rowHeight = { station: 60, run: 40, sidecar: 46, compaction: 56 };
const laneWidth = 40;
const left = 34;
// Branch lines take these in turn; the main line has its own.
const inks = ["var(--line-1)", "var(--line-2)", "var(--line-3)", "var(--line-4)"];

export const x = (lane: number) => left + lane * laneWidth;
const ink = (lane: number) => (lane ? inks[(lane - 1) % inks.length] : "var(--green)");

function diamond(cx: number, cy: number, r: number) {
  return `M${cx} ${cy - r}L${cx + r} ${cy}L${cx} ${cy + r}L${cx - r} ${cy}Z`;
}

function Gate({ cx, cy, gate }: { cx: number; cy: number; gate: "pass" | "fail" }) {
  return (
    <g className={classes(styles.gate, gate === "fail" && styles.fail)}>
      <path d={diamond(cx, cy, 10)} />
      <path className={styles.sign} d={gate === "pass" ? `M${cx - 4} ${cy}l3 3 5-6` : `M${cx - 3} ${cy - 3}l6 6m0-6l-6 6`} />
    </g>
  );
}

export function Drawing({ map, centres, width, height }: { map: LineMap; centres: number[]; width: number; height: number }) {
  const byId = new Map(map.stops.map((s) => [s.id, s]));
  // Main line last, so that it lies on top at the forks.
  const edges = map.stops.filter((s) => s.parent).sort((a, b) => Number(a.onMain) - Number(b.onMain));
  return (
    <svg className={styles.drawing} width={width} height={height} aria-hidden="true">
      {map.stops
        .filter((s) => s.kind === "compaction")
        .map((s) => (
          <line key={s.id} className={styles.zone} x1={0} x2="100%" y1={centres[s.row]} y2={centres[s.row]} />
        ))}
      {edges.map((stop) => {
        const parent = byId.get(stop.parent!)!;
        const [x1, y1, x2, y2] = [x(parent.lane), centres[parent.row], x(stop.lane), centres[stop.row]];
        const bend = Math.min(y2 - y1, Math.abs(x2 - x1));
        return (
          <path
            key={stop.id}
            className={classes(styles.track, !stop.onMain && styles.branch)}
            style={{ stroke: ink(stop.lane) }}
            d={x1 === x2 ? `M${x1} ${y1}V${y2}` : `M${x1} ${y1}L${x2} ${y1 + bend}V${y2}`}
          />
        );
      })}
      {map.spurs.map((spur, i) => {
        const from = byId.get(spur.from)!;
        const y1 = centres[spur.fromRow];
        const y2 = centres[spur.toRow] ?? height - 12;
        const to = spur.to ? byId.get(spur.to)! : undefined;
        const side = x(spur.lane);
        const bend = Math.min(22, (y2 - y1) / 2);
        return (
          <g key={i}>
            <path
              className={classes(styles.spur, spur.gate === "fail" && styles.fail)}
              d={`M${x(from.lane)} ${y1}L${side} ${y1 + bend}` + (to ? `V${y2 - bend}L${x(to.lane)} ${y2}` : `V${y2}`)}
            />
            {spur.gate && <Gate cx={side} cy={(y1 + y2) / 2} gate={spur.gate} />}
          </g>
        );
      })}
      {map.stops.map((stop) => {
        const [cx, cy] = [x(stop.lane), centres[stop.row]];
        const style = { stroke: ink(stop.lane) };
        return (
          <g key={stop.id}>
            {stop.head && <circle className={styles.here} cx={cx} cy={cy} r={12} />}
            {stop.gate && stop.kind !== "sidecar" ? (
              <Gate cx={cx} cy={cy} gate={stop.gate} />
            ) : stop.kind === "compaction" ? (
              <rect className={styles.stop} style={style} x={cx - 8} y={cy - 8} width={16} height={16} />
            ) : (
              <circle className={classes(styles.stop, stop.kind !== "station" && styles.minor)} style={style} cx={cx} cy={cy} r={stop.kind === "station" ? 10 : 5} />
            )}
          </g>
        );
      })}
    </svg>
  );
}
