import { useEffect, useState } from "react";
import { api } from "../../lib/api";
import { timelineRows } from "../../lib/text";
import type { TimelineView } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Dialog } from "../../ui/Dialog";
import { Actions } from "../../ui/Layout";
import { Picker } from "../../ui/Picker";

// The branch picker: choosing an event continues the session from there.
export function Branches({ id, onPick, onClose }: { id: string; onPick: (eventId: string, label: string) => void; onClose: () => void }) {
  const [view, setView] = useState<TimelineView>();
  const [error, setError] = useState("");
  useEffect(() => {
    api.timeline(id).then(setView, (e: Error) => setError(e.message));
  }, [id]);

  if (!view || !view.events?.length) {
    return (
      <Dialog title="Branch timeline" onClose={onClose}>
        <p>{error || (view ? "There is no event to branch from yet." : "Loading timeline…")}</p>
        <Actions>
          <Button data-autofocus onClick={onClose}>
            Back
          </Button>
        </Actions>
      </Dialog>
    );
  }
  const rows = timelineRows(view.events, view.head);
  const key = (i: number) => `${rows[i].event.id}:${i}`;
  const head = rows.findIndex((r) => r.head);
  return (
    <Picker
      title="Branch from an event"
      initial={head < 0 ? undefined : key(head)}
      onClose={onClose}
      choices={rows.map((row, i) => ({
        key: key(i),
        depth: row.depth,
        label: `${row.head ? "● " : ""}${row.fork ? `⎇ ${row.fork} · ` : ""}${row.role}: ${row.text}`,
        run: () => onPick(row.event.id, row.text),
      }))}
    />
  );
}
