import { Syntax } from "../../ui/Syntax";
import { useEffect, useRef, useState } from "react";
import { cx } from "../../lib/cx";
import { clip, prettyJSON } from "../../lib/format";
import { isTyping } from "../../lib/keys";
import { describeTool, parseArgs, type ToolItem, type ToolLine } from "../../lib/notebook";
import { exitWords, readOutput } from "../../lib/toolOutput";
import { Button } from "../../ui/Button";
import { Clamp } from "../../ui/Clamp";
import { CopyButton } from "../../ui/CopyButton";
import { Dialog } from "../../ui/Dialog";
import { Icon } from "../../ui/Icon";
import { Status } from "../../ui/Status";
import { ToolMark } from "../../ui/ToolMark";
import { ToolArgs } from "./ToolArgs";
import styles from "./ToolDrawer.module.css";

const verbs: Record<string, string> = {
  run: "Command",
  read: "Read file",
  list: "List folder",
  edit: "Edit file",
  write: "Write file",
  grep: "Search in files",
  glob: "Find files",
  "search web": "Web search",
  delegate: "Hand over to an agent",
};
// "Show all" must mean it; only what would freeze the page is cut.
const mostShown = 1_000_000;

const titleOf = (line: ToolLine) => (line.kind === "call" ? line.verb : (verbs[line.verb] ?? line.verb));
const inputName: Partial<Record<ToolLine["kind"], string>> = { command: "Command", edit: "Change", write: "Content", agent: "Task" };

function Input({ tool, line }: { tool: ToolItem; line: ToolLine }) {
  const [raw, setRaw] = useState(false);
  const command = tool.name === "bash" ? parseArgs(tool.args).command : undefined;
  return (
    <section>
      <header>
        <h3>{inputName[line.kind] ?? "Input"}</h3>
        <Button size="sm" aria-pressed={raw} title="The arguments as the agent sent them" onClick={() => setRaw(!raw)}>
          Raw
        </Button>
        <CopyButton text={typeof command === "string" && !raw ? command : prettyJSON(tool.args)} what="input" />
      </header>
      <Clamp height="20rem">{raw ? <pre><Syntax language="json" text={clip(prettyJSON(tool.args))} /></pre> : <ToolArgs name={tool.name} args={tool.args} />}</Clamp>
    </section>
  );
}

function Output({ tool, failed }: { tool: ToolItem; failed: boolean }) {
  const output = readOutput(tool.name, tool.output ?? "");
  const lines = output.text ? output.text.split("\n").length : 0;
  const facts = [...exitWords(output), lines > 0 && `${lines.toLocaleString()} ${lines === 1 ? "line" : "lines"}`].filter(Boolean);
  return (
    <section>
      <header>
        <h3>{tool.status === "denied" ? "Why it was denied" : "Output"}</h3>
        <span>{facts.join(" · ")}</span>
        {output.text && <CopyButton text={output.text} what="output" />}
      </header>
      {output.text ? (
        <Clamp height="36rem">
          <div className={cx(styles.output, failed && styles.failed)}>{clip(output.text, mostShown)}</div>
        </Clamp>
      ) : (
        <p>{tool.status ? "It printed nothing." : "Still running…"}</p>
      )}
    </section>
  );
}

export function ToolDrawer({
  tools,
  index,
  onStep,
  onClose,
}: {
  tools: ToolItem[];
  index: number;
  onStep: (id: number) => void;
  onClose: () => void;
}) {
  const tool = tools[index];
  const body = useRef<HTMLDivElement>(null);
  const line = describeTool(tool.name, tool.args);
  const status = tool.status ?? "running";

  const step = (by: number) => {
    const next = tools[index + by];
    if (next) onStep(next.id);
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return;
      // The dialog's own cancel only hears trusted key input. preventDefault also
      // keeps this press from arming the turn cancel.
      if (e.key === "Escape") onClose();
      else if (e.key === "j") step(1);
      else if (e.key === "k") step(-1);
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });
  useEffect(() => {
    body.current!.scrollTop = 0;
  }, [tool.id]);

  return (
    <Dialog title={`${line.verb} ${line.target}`} drawer testid="tool-drawer" onClose={onClose}>
      <header className={styles.head}>
        <ToolMark name={tool.name} status={status} />
        <h2>{titleOf(line)}</h2>
        <Status status={status} />
        <nav aria-label="Tool calls">
          <Button size="sm" onClick={() => step(-1)} disabled={index === 0} aria-label="Previous call" title="Previous (k)">
            <Icon name="up" />
          </Button>
          <span>
            {index + 1} of {tools.length}
          </span>
          <Button size="sm" onClick={() => step(1)} disabled={index === tools.length - 1} aria-label="Next call" title="Next (j)">
            <Icon name="down" />
          </Button>
        </nav>
        <Button size="sm" onClick={onClose} aria-label="Close" title="Close (Esc)">
          <Icon name="cross" />
        </Button>
      </header>
      {/* Keyed, so that the next call starts folded. */}
      <div key={tool.id} className={styles.scroll} ref={body} tabIndex={0} data-autofocus>
        <Input tool={tool} line={line} />
        <Output tool={tool} failed={status === "error" || status === "denied"} />
      </div>
    </Dialog>
  );
}
