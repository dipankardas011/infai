import { useState } from "react";
import { Dialog } from "./Dialog";
import { Listbox, type Option } from "./Listbox";
import { TextInput } from "./TextInput";

export interface Choice extends Option {
  run: () => void;
}

// A filterable list: type, move with the arrows, Enter picks.
export function Picker({
  title,
  choices,
  initial,
  onClose,
}: {
  title: string;
  choices: Choice[];
  initial?: string;
  onClose: () => void;
}) {
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState<number | null>(null);
  const needle = query.toLowerCase();
  const matches = choices.filter((c) => `${c.label} ${c.detail ?? ""}`.toLowerCase().includes(needle));
  // Many sessions share a path, so a label match outranks a detail match.
  if (needle) matches.sort((a, b) => Number(b.label.toLowerCase().includes(needle)) - Number(a.label.toLowerCase().includes(needle)));
  const start = needle ? 0 : Math.max(0, matches.findIndex((c) => c.key === initial));
  const selected = Math.max(0, Math.min(index ?? start, matches.length - 1));

  const pick = (choice: Choice) => {
    onClose();
    choice.run();
  };

  return (
    <Dialog title={title} onClose={onClose}>
      <TextInput
        data-autofocus
        value={query}
        aria-label={title}
        placeholder={`${title}…`}
        onChange={(e) => {
          setQuery(e.target.value);
          setIndex(null);
        }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") setIndex(Math.min(selected + 1, matches.length - 1));
          else if (e.key === "ArrowUp") setIndex(Math.max(selected - 1, 0));
          else if (e.key === "Enter" && matches[selected]) pick(matches[selected]);
          else return;
          e.preventDefault();
        }}
      />
      <Listbox options={matches} selected={selected} onPick={pick} />
    </Dialog>
  );
}
