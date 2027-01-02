import { useNavigate } from "react-router";
import { label } from "../../lib/home";
import { commandEvent, commands, pages } from "../../lib/text";
import type { SessionSummary } from "../../lib/types";
import { Picker } from "../../ui/Picker";

// Ctrl/Cmd+K: every command, then every session.
export function Palette({ sessions, inSession, onClose }: { sessions: SessionSummary[]; inSession: boolean; onClose: () => void }) {
  const navigate = useNavigate();
  return (
    <Picker
      title="Command or session"
      onClose={onClose}
      choices={[
        ...commands
          .filter((c) => inSession || !c.session)
          .map((c) => ({
            key: c.name,
            label: c.name,
            detail: c.help,
            run: () => {
              if (pages[c.name]) navigate(pages[c.name]);
              // After the dialog is gone, or the session would think it is still open.
              else setTimeout(() => window.dispatchEvent(new CustomEvent(commandEvent, { detail: c.name })));
            },
          })),
        ...sessions.map((s) => ({
          key: s.id,
          label: label(s),
          detail: s.cwd ?? "",
          run: () => void navigate(`/sessions/${s.id}`),
        })),
      ]}
    />
  );
}
