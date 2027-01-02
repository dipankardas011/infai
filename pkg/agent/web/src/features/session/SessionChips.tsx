import { count } from "../../lib/format";
import { Button } from "../../ui/Button";
import { Chip } from "../../ui/Chip";
import { Meter } from "../../ui/Meter";
import { Select } from "../../ui/Select";
import type { SessionActions } from "./useSessionActions";
import type { SessionPage } from "./useSessionPage";
import composer from "../composer/Composer.module.css";

// Model, thinking and context, under the message box.
export function SessionChips({ page, actions, used, contextWindow }: { page: SessionPage; actions: SessionActions; used: number; contextWindow: number }) {
  const { meta, live, child, running, thinking, setThinking, thinkingLevels } = page;
  return (
    <>
      <Button size="sm" className={composer.model} onClick={actions.pickModel} disabled={!live || child || running} title="Switch model (Alt+M)">
        <span>{meta ? `${meta.provider}/${meta.model}` : "…"}</span>
      </Button>
      <Chip>
        thinking
        <Select bare value={thinking} onChange={(e) => setThinking(e.target.value)} disabled={!live || child || !thinkingLevels.length} title="Alt+T">
          {!thinkingLevels.includes(thinking) && <option value={thinking}>{thinking || "off"}</option>}
          {thinkingLevels.map((level) => (
            <option key={level}>{level}</option>
          ))}
        </Select>
      </Chip>
      <Chip as="span" className={composer.gauge} title="Context used">
        <Meter value={used} max={contextWindow} label="context used" />
        {count(used)}/{contextWindow ? count(contextWindow) : "?"}
      </Chip>
    </>
  );
}
