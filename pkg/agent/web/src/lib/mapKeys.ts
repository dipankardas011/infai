import type { LineMap, Stop } from "./map.ts";

// The stop a key leads to from at: undefined when there is none that way, null
// when the key does not move.
export function neighbour(map: LineMap, at: Stop, key: string): Stop | undefined | null {
  if (key === "ArrowDown" || key === "j") return map.stops[at.row + 1];
  if (key === "ArrowUp" || key === "k") return map.stops[at.row - 1];
  if (key === "ArrowLeft") return map.stops.find((s) => s.id === at.parent);
  if (key === "ArrowRight") return map.stops.filter((s) => s.parent === at.id).sort((a, b) => Number(a.onMain) - Number(b.onMain))[0];
  if (key === "Home") return map.stops[0];
  if (key === "End") return map.stops.find((s) => s.head) ?? map.stops.at(-1);
  return null;
}
