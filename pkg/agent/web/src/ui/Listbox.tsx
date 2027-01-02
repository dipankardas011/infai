import { cx } from "../lib/cx";
import styles from "./Listbox.module.css";

export interface Option {
  key: string;
  label: string;
  detail?: string;
  depth?: number;
}

// The list under a text field that keeps the focus: picker and suggestions.
export function Listbox<T extends Option>({
  options,
  selected,
  onPick,
  label,
  className,
}: {
  options: T[];
  selected: number;
  onPick: (option: T) => void;
  label?: string;
  className?: string;
}) {
  return (
    <ul className={cx(styles.list, className)} role="listbox" aria-label={label}>
      {options.map((option, i) => (
        <li
          key={option.key}
          role="option"
          aria-selected={i === selected}
          style={option.depth ? { paddingLeft: `${0.9 + option.depth}rem` } : undefined}
          ref={i === selected ? (el) => el?.scrollIntoView({ block: "nearest" }) : undefined}
          // The field keeps the focus.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => onPick(option)}
        >
          {option.label} <small>{option.detail}</small>
        </li>
      ))}
    </ul>
  );
}
