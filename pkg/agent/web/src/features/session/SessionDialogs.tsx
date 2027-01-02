import { count } from "../../lib/format";
import { Picker } from "../../ui/Picker";
import { Branches } from "./Branches";
import { PromptForm } from "./PromptForm";
import { Stats } from "./Stats";
import type { SessionActions } from "./useSessionActions";
import type { SessionPage } from "./useSessionPage";

export function SessionDialogs({
  page,
  actions,
  contextWindow,
  projectName,
}: {
  page: SessionPage;
  actions: SessionActions;
  contextWindow: number;
  projectName: (id?: string) => string;
}) {
  const { id, open, setOpen, timeline, info, meta, agents } = page;
  const close = () => setOpen(undefined);
  if (open?.kind === "stats")
    return (
      <Stats
        id={id}
        status={timeline.status}
        info={info}
        usage={timeline.usage}
        contextWindow={contextWindow}
        tasks={timeline.checklist}
        prompts={timeline.prompts}
        resources={timeline.resources}
        mcp={timeline.mcp}
        childIds={agents.map((a) => a.id)}
        projectName={projectName}
        onClose={close}
      />
    );
  if (open?.kind === "branches") return <Branches id={id} onPick={actions.branch} onClose={close} />;
  if (open?.kind === "models")
    return (
      <Picker
        title="Switch model"
        initial={JSON.stringify([meta?.provider, meta?.model])}
        onClose={close}
        choices={open.models.map((m) => ({
          key: JSON.stringify([m.provider_name, m.model_name]),
          label: `${m.provider_name}/${m.model_name}`,
          detail: m.context_window ? `ctx ${count(m.context_window)}` : "",
          run: () => void actions.setModel(m.provider_name, m.model_name),
        }))}
      />
    );
  if (open?.kind === "prompt")
    return <PromptForm prompt={open.prompt} preset={open.preset} onRender={(args) => void actions.renderPrompt(open.prompt, args)} onClose={close} />;
  return null;
}
