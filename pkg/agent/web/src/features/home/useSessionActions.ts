import { useState } from "react";
import { api } from "../../lib/api";
import { markClosed, unmarkClosed } from "../../lib/closed";
import { type Group, isChild, label, type Row } from "../../lib/home";
import { nilId } from "../../lib/text";
import type { SessionSummary } from "../../lib/types";
import { confirmDialog, promptDialog } from "../../ui/Ask";
import type { MenuItem } from "../../ui/Menu";

// What the ledger's menus do.
export function useSessionActions(onChange: () => void) {
  const [error, setError] = useState("");

  const act = (request: Promise<unknown>) => {
    setError("");
    request.then(onChange, (e: Error) => {
      setError(e.message);
      onChange();
    });
  };
  const rename = async (s: SessionSummary) => {
    const name = (await promptDialog({ title: "Rename session", action: "Rename", value: s.name ?? "" }))?.trim();
    if (name) act(api.renameSession(s.id, name));
  };
  const close = (row: Row) => {
    markClosed(row.session.id);
    act(
      api.closeSession(row.session.id).then(
        // Its agents closed with it.
        () => row.agents.forEach((a) => markClosed(a.session.id)),
        (e) => {
          unmarkClosed(row.session.id);
          throw e;
        },
      ),
    );
  };
  const remove = async (s: SessionSummary) => {
    const sure = await confirmDialog({
      title: "Delete session",
      message: `Delete session "${label(s)}" and its history? This cannot be undone.`,
      action: "Delete",
      danger: true,
    });
    if (sure) act(api.removeSession(s.id));
  };
  const renameProject = async (group: Group) => {
    const name = (await promptDialog({ title: "Rename project", action: "Rename", value: group.name }))?.trim();
    if (name && name !== group.name) act(api.renameProject(group.projectId!, name));
  };

  const actions = (row: Row): MenuItem[] => {
    const s = row.session;
    // Child agents live, close and are deleted with their caller.
    const own = !isChild(s) && (!s.parent_id || s.parent_id === nilId);
    return [
      { label: "Rename", run: () => void rename(s) },
      ...(s.active && !isChild(s) ? [{ label: "Close", run: () => close(row) }] : []),
      ...(own ? [{ label: "Delete", danger: true, run: () => void remove(s) }] : []),
    ];
  };

  return { error, actions, renameProject };
}
