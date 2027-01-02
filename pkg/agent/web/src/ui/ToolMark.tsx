import { cx } from "../lib/cx";
import { toolIcon } from "../lib/icons";
import { Icon } from "./Icon";
import styles from "./ToolMark.module.css";

// A tool's icon in the colour of how its call went.
export function ToolMark({ name, status }: { name: string; status: string }) {
  return (
    <span className={cx(styles.mark, styles[status])} aria-label={status}>
      <Icon name={toolIcon(name)} />
    </span>
  );
}
