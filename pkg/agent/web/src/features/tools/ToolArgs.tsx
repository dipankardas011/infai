import { Syntax } from "../../ui/Syntax";
// What a tool call would do, laid out the way it is reviewed.
import { clip } from "../../lib/format";
import { diffLines, parseArgs } from "../../lib/notebook";
import styles from "./ToolArgs.module.css";

function Diff({ before, after }: { before: string; after: string }) {
  const diff = diffLines(clip(before), clip(after));
  return (
    <pre>
      {diff.map((line, i) => (
        <span key={i} className={line.mark === "+" ? styles.add : line.mark === "-" ? styles.del : styles.same}>
          {`${line.mark} ${line.text}\n`}
        </span>
      ))}
    </pre>
  );
}

function Value({ value }: { value: unknown }) {
  if (typeof value === "string") return value.includes("\n") ? <pre>{clip(value)}</pre> : <span>{clip(value)}</span>;
  if (Array.isArray(value)) {
    return value.length ? (
      <ul>
        {value.map((v, i) => (
          <li key={i}>
            <Value value={v} />
          </li>
        ))}
      </ul>
    ) : (
      <span>none</span>
    );
  }
  if (value && typeof value === "object") return <Fields fields={value as Record<string, unknown>} />;
  return <span>{String(value)}</span>;
}

function Fields({ fields }: { fields: Record<string, unknown> }) {
  return (
    <dl className={styles.fields}>
      {Object.entries(fields).map(([key, value]) => (
        <div key={key}>
          <dt>{key.replaceAll("_", " ")}</dt>
          <dd>
            <Value value={value} />
          </dd>
        </div>
      ))}
    </dl>
  );
}

export function ToolArgs({ name, args }: { name: string; args: string }) {
  const a = parseArgs(args);
  const text = (key: string) => (typeof a[key] === "string" ? (a[key] as string) : undefined);

  if (name === "bash" && text("command") !== undefined) {
    return (
      <>
        <small>
          in {text("workdir") || "workspace root"}
          {typeof a.timeout === "number" && ` · timeout ${a.timeout}s`}
        </small>
        <pre><Syntax language="bash" text={clip(text("command")!)} /></pre>
      </>
    );
  }
  if (name === "edit" && text("path")) {
    return (
      <>
        <small>
          {text("path")} · replace {a.replace_all ? "every" : "first"} exact match
        </small>
        <Diff before={text("old_string") ?? ""} after={text("new_string") ?? ""} />
      </>
    );
  }
  if (name === "write" && text("path")) {
    return (
      <>
        <small>{text("path")} · replaces the complete file</small>
        <Diff before="" after={text("content") ?? ""} />
      </>
    );
  }
  if (name.startsWith("delegate_") && text("task")) {
    return (
      <>
        <small>
          {text("agent_name")} · in {text("cwd") || "caller workspace"} · {String(a.max_turns ?? "default")} turns
        </small>
        <pre>{clip(text("task")!)}</pre>
        {text("acceptance_script") && (
          <>
            <small>acceptance script (must be read-only)</small>
            <pre><Syntax language="bash" text={clip(text("acceptance_script")!)} /></pre>
          </>
        )}
      </>
    );
  }
  if (Object.keys(a).length) return <Fields fields={a} />;
  // Not an object: what would run is still shown, as it came.
  return args && args !== "{}" ? <pre>{clip(args)}</pre> : <small>no arguments</small>;
}
