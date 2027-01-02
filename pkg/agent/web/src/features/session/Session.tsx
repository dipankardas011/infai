import { useEffect } from "react";
import { contextTokens } from "../../lib/format";
import type { ToolItem } from "../../lib/notebook";
import type { Project, SessionSummary } from "../../lib/types";
import { Composer } from "../composer/Composer";
import { Notebook } from "../notebook/Notebook";
import { ToolDrawer } from "../tools/ToolDrawer";
import { SessionBar } from "./SessionBar";
import { SessionBlank } from "./SessionBlank";
import { SessionChips } from "./SessionChips";
import { SessionDialogs } from "./SessionDialogs";
import { SessionDock } from "./SessionDock";
import { SessionRail } from "./SessionRail";
import { useReadRequest } from "./useReadRequest";
import { useSessionActions } from "./useSessionActions";
import { useSessionKeys } from "./useSessionKeys";
import { useSessionPage } from "./useSessionPage";

export function Session({
  id,
  sessions,
  projects,
  onChange,
}: {
  id: string;
  sessions: SessionSummary[];
  projects: Project[];
  onChange: () => void;
}) {
  const page = useSessionPage(id, sessions, onChange);
  const actions = useSessionActions(page);
  useSessionKeys(page, actions);
  useReadRequest(page);

  const { timeline, meta, info, connection, live, running, child, closed, parentId, agents, composer, transcript, setOpen } = page;
  const { status, approval, elicitation, checklist } = timeline;
  const contextWindow = info?.context_window || meta?.last_turn_meta?.context_window || 0;
  const projectName = (projectId?: string) => projects.find((p) => p.id === projectId)?.name ?? "—";
  const tools = timeline.items.filter((item): item is ToolItem => item.kind === "tool");
  const shownTool = tools.findIndex((t) => t.id === page.toolId);
  const asking = live && approval && approval.id !== page.answered ? approval : null;
  const eliciting = live && elicitation && elicitation.id !== page.answered ? elicitation : null;

  useEffect(() => {
    document.title = `${meta?.name || id.slice(-8)} · infaiw`;
    return () => {
      document.title = "infaiw";
    };
  }, [id, meta?.name]);

  return (
    <main data-asking={asking || eliciting ? true : undefined}>
      <SessionBar
        id={id}
        name={meta?.name || id.slice(-8)}
        kind={child ? meta?.agent_kind?.replaceAll("_", " ") : undefined}
        status={live ? status : connection}
        word={live ? status.replaceAll("_", " ") : connection}
        parent={parentId ? { id: parentId, name: page.parentName || "caller" } : undefined}
        project={projectName(meta?.project_id)}
        cwd={meta?.cwd}
        onStop={running && !child ? actions.cancel : undefined}
        items={[
          { label: "Stats", hint: "Alt+S", run: () => setOpen({ kind: "stats" }), disabled: !!closed },
          { label: "Timeline", hint: "/timeline", run: () => setOpen({ kind: "branches" }), disabled: !!closed },
          { label: "Compact", hint: "/compact", run: actions.compact, disabled: !live || child },
          { label: "Report", hint: "/report", run: actions.report, disabled: !!closed },
          { label: "Rename", hint: "/rename", run: () => void actions.rename(""), disabled: !!closed },
          { label: "Close", hint: "Alt+W", run: actions.close, disabled: !page.closable },
          { label: "Delete", hint: "/delete", run: () => void actions.remove(), disabled: !!parentId, danger: true },
        ]}
      />
      <Notebook
        handle={transcript}
        items={timeline.items}
        pending={timeline.pending}
        running={live && (status === "busy" || status === "compacting")}
        blank={<SessionBlank connection={connection} problem={page.problem} closed={!!closed} child={child} />}
        rail={<SessionRail tasks={checklist} agents={agents} />}
        dock={
          <SessionDock page={page} asking={asking} eliciting={eliciting}>
            {!closed && (
              <Composer
                draftKey={id}
                handle={composer}
                chips={<SessionChips page={page} actions={actions} used={contextTokens(timeline.usage)} contextWindow={contextWindow} />}
                disabled={!live || page.concluded || child}
                placeholder={
                  child
                    ? "This agent takes no messages; open the caller session to continue"
                    : "Message — Enter sends, Shift+Enter for a new line, / for commands"
                }
                prompts={timeline.prompts}
                skills={info?.skills ?? []}
                resources={timeline.resources}
                acceptsImages={!info?.input_modalities?.length || info.input_modalities.includes("image")}
                onSubmit={actions.send}
                onError={(text) => page.setMessage({ text, error: true })}
                onCyclePolicy={actions.cyclePolicy}
                onScroll={(direction, small) => transcript.current?.scroll(direction, small)}
              />
            )}
          </SessionDock>
        }
        onOpen={page.setToolId}
      />
      {shownTool >= 0 && <ToolDrawer tools={tools} index={shownTool} onStep={page.setToolId} onClose={() => page.setToolId(null)} />}
      <SessionDialogs page={page} actions={actions} contextWindow={contextWindow} projectName={projectName} />
    </main>
  );
}
