import { iconPaths } from "../lib/iconPaths";
import type { IconName } from "../lib/icons";

export function Icon({ name }: { name: IconName }) {
  const [viewBox, path] = iconPaths[name];
  return (
    <svg className={`icon ${name}`} viewBox={viewBox} aria-hidden="true">
      <path d={path} />
    </svg>
  );
}
