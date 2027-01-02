import { type FormEvent, useEffect, useRef, useState } from "react";
import { api } from "../../lib/api";
import { cx } from "../../lib/cx";
import { isTyping } from "../../lib/keys";
import { approvalTitle } from "../../lib/notebook";
import type { Approval, LearningGuidance, LearningReport } from "../../lib/types";
import { Button } from "../../ui/Button";
import { PromptCard } from "../../ui/Card";
import { Actions } from "../../ui/Layout";
import { Notice } from "../../ui/Notice";
import { TextInput } from "../../ui/TextInput";
import { ToolArgs } from "../tools/ToolArgs";
import styles from "./Cards.module.css";

// contracts.LearnFromExperienceTool: it cannot be denied without guidance.
const learnTool = "learn_from_experience";

function Report({ args }: { args: string }) {
  let report: LearningReport = {};
  try {
    report = JSON.parse(args) ?? {};
  } catch {
    report = { observed: args };
  }
  return (
    <div>
      <small>{report.kind?.replaceAll("_", " ")}</small>
      <p>{report.observed}</p>
      {report.why_it_matters && <p>Why: {report.why_it_matters}</p>}
      <details>
        <summary>everything</summary>
        <ToolArgs name={learnTool} args={args} />
      </details>
    </div>
  );
}

// Mount keyed by approval id.
export function ApprovalCard({ approval, onDone }: { approval: Approval; onDone: () => void }) {
  const learning = approval.tool_call.function.name === learnTool;
  const [writing, setWriting] = useState(false);
  const [held, setHeld] = useState(false);
  const [error, setError] = useState("");
  const [now, setNow] = useState(Date.now());
  const sending = useRef(false);
  const expires = approval.expires_at && !held ? Date.parse(approval.expires_at) : null;

  useEffect(() => {
    if (expires === null) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [expires]);

  const send = async (decision: string, guidance?: string | LearningGuidance) => {
    if (sending.current) return;
    sending.current = true;
    setError("");
    try {
      await api.approve(approval, decision, guidance);
      if (decision === "hold") setHeld(true);
      else onDone();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      sending.current = false;
    }
  };

  const explain = () => {
    // Otherwise it would approve itself while the guidance is being typed.
    if (expires !== null) void send("hold");
    setWriting(true);
  };
  const deny = () => (learning ? explain() : void send("deny"));

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.repeat || e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return;
      if (document.querySelector("[role=dialog]")) return;
      if (e.key === "y") void send("approve");
      else if (e.key === "n") deny();
      else if (e.key === "r") explain();
      else if (e.key === "h" && expires !== null) void send("hold");
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    void send(
      "deny_with_reason",
      learning ? { wrong: String(data.get("wrong")), instead: String(data.get("instead")) } : String(data.get("reason")),
    );
  };

  return (
    <PromptCard className={cx(styles.card, styles.approval)} data-testid="approval-card" role="group" aria-label="Approval" tabIndex={-1}>
      <div className={styles.title}>
        <h2>{learning ? "Learn from this?" : approvalTitle(approval.tool_call.function.name)}</h2>
        {expires !== null && (
          <span className={styles.countdown}>
            {learning ? "learning" : "auto-approves"} in {Math.max(0, Math.ceil((expires - now) / 1000))}s
          </span>
        )}
      </div>
      <div className={styles.review}>
        {learning ? (
          <Report args={approval.tool_call.function.arguments} />
        ) : (
          <ToolArgs name={approval.tool_call.function.name} args={approval.tool_call.function.arguments} />
        )}
      </div>
      {writing ? (
        <Actions
          as="form"
          onSubmit={submit}
          onKeyDown={(e) => {
            if (e.key !== "Escape") return;
            e.preventDefault();
            setWriting(false);
          }}
        >
          {learning ? (
            <>
              <TextInput name="wrong" required maxLength={150} placeholder="What is wrong?" autoFocus />
              <TextInput name="instead" maxLength={250} placeholder="What should it understand instead? (optional)" />
            </>
          ) : (
            <TextInput name="reason" required placeholder="Why not? Enter denies, Esc goes back" autoFocus />
          )}
          <Button type="submit">{learning ? "Send guidance" : "Deny with reason"}</Button>
        </Actions>
      ) : (
        <Actions>
          <Button variant="primary" onClick={() => void send("approve")}>
            {learning ? "Learn" : "Approve"} <kbd>y</kbd>
          </Button>
          <Button onClick={deny}>
            {learning ? "Guidance" : "Deny"} <kbd>n</kbd>
          </Button>
          {!learning && (
            <Button onClick={explain}>
              Deny with reason <kbd>r</kbd>
            </Button>
          )}
          {expires !== null && (
            <Button onClick={() => void send("hold")}>
              Hold <kbd>h</kbd>
            </Button>
          )}
          <small>from the message box, press Tab first</small>
        </Actions>
      )}
      {error && <Notice error>{error}</Notice>}
    </PromptCard>
  );
}
