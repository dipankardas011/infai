import {
  ArrowDown,
  ArrowDownToLine,
  ArrowUp,
  ArrowUpRight,
  Brain,
  Check,
  ChevronDown,
  ChevronRight,
  Clipboard,
  CornerDownLeft,
  CornerLeftUp,
  createLucideIcon,
  Crosshair,
  Ellipsis,
  FolderOpen,
  Hexagon,
  type LucideIcon,
  Plug,
  RotateCw,
  Shield,
  SquareTerminal,
  Triangle,
  User,
  X,
} from "lucide-react";
import type { IconName } from "../lib/icons";

// Drawn here on the same 24px grid, where the set has no square equivalent.
const Sidecar = createLucideIcon("sidecar", [
  ["path", { d: "M9 9h12v12H9z", key: "front" }],
  ["path", { d: "M5 15H3V3h12v2", key: "back" }],
]);
const Swarm = createLucideIcon("swarm", [
  ["path", { d: "M3 5h17M3 12h17M3 19h17", key: "lines" }],
  ["path", { d: "m17 2 3 3-3 3M17 9l3 3-3 3M17 16l3 3-3 3", key: "heads" }],
]);
const Nested = createLucideIcon("nested", [["path", { d: "M7 3v10h12", key: "elbow" }]]);
const Pending = createLucideIcon("pending", [["path", { d: "M5 5h14v14H5z", key: "box" }]]);
const Progress = createLucideIcon("progress", [
  ["path", { d: "M5 5h14v14H5z", key: "box" }],
  ["path", { d: "M5 5h7v14H5z", fill: "currentColor", key: "half" }],
]);
const Stop = createLucideIcon("stop", [["path", { d: "M6 6h12v12H6z", fill: "currentColor", key: "box" }]]);
const Prompt = createLucideIcon("prompt", [["path", { d: "m7 5 11 7-11 7z", fill: "currentColor", key: "mark" }]]);

const icons: Record<IconName, LucideIcon> = {
  interactive: Hexagon,
  sidecar: Sidecar,
  brain: Brain,
  loop: RotateCw,
  swarm: Swarm,
  tool: Triangle,
  child: ArrowUpRight,
  plug: Plug,
  search: Crosshair,
  fetch: ArrowDownToLine,
  closed: ChevronRight,
  open: ChevronDown,
  check: Check,
  cross: X,
  pending: Pending,
  progress: Progress,
  stop: Stop,
  up: ArrowUp,
  down: ArrowDown,
  parent: CornerLeftUp,
  nested: Nested,
  enter: CornerDownLeft,
  more: Ellipsis,
  prompt: Prompt,
  person: User,
  shield: Shield,
  // Not two squares: those are a sidecar.
  copy: Clipboard,
  folder: FolderOpen,
  terminal: SquareTerminal,
};

export function Icon({ name }: { name: IconName }) {
  const Glyph = icons[name];
  return <Glyph className={`icon ${name}`} aria-hidden="true" />;
}
