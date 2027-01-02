import type { ReactNode } from "react";
import { Link } from "react-router";
import { cx } from "../../lib/cx";
import type { Approval, Elicitation } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Card } from "../../ui/Card";
import { Actions } from "../../ui/Layout";
import { Notice, noticeClass } from "../../ui/Notice";
import { ApprovalCard } from "../cards/Approval";
import { ElicitationCard } from "../cards/Elicitation";
import { SessionStrip } from "./SessionRail";
import type { SessionPage } from "./useSessionPage";
import styles from "./SessionDock.module.css";

// Everything that stays at the foot of the page; children is the composer.
export function SessionDock({
  page,
  asking,
  eliciting,
  children,
}: {
  page: SessionPage;
  asking: Approval | null;
  eliciting: Elicitation | null;
  children: ReactNode;
}) {
  const { id, timeline, connection, problem, live, closed, reopen, message, setMessage, setAnswered, composer, concluded, armed, agents } = page;
  // Back to the message box, so that the next keystroke typed cannot answer the
  // next approval.
  const onAnswered = (requestId: string) => {
    setAnswered(requestId);
    composer.current?.focus();
  };
  return (
    <>
      <SessionStrip tasks={timeline.checklist} agents={agents} />
      {!closed && timeline.mcp.some((s) => s.reason) && (
        <details className={cx(noticeClass(true), styles.notice, styles.error)}>
          <summary>MCP servers unavailable</summary>
          {timeline.mcp.map((s) => `${s.server}: ${s.reason}`).join("\n")}
        </details>
      )}
      {problem && !live && !closed && connection !== "failed" && (
        <Notice error className={cx(styles.notice, styles.error)}>
          {problem}
        </Notice>
      )}
      {message && (
        <Notice error={message.error} className={cx(styles.notice, styles.line, message.error && styles.error)} role="status">
          <span>{message.text}</span>
          <Button size="sm" onClick={() => setMessage(undefined)}>
            dismiss
          </Button>
        </Notice>
      )}
      {closed && (
        <Card className={styles.closed}>
          <div>
            <b>{closed === "here" ? "Session closed." : "This session is not open."}</b>{" "}
            {closed === "here" ? "Its MCP processes were released; the history is saved." : "It was closed elsewhere, or the server restarted."}
          </div>
          <Actions>
            <Button variant="primary" onClick={reopen} autoFocus>
              Reopen
            </Button>
            <Link to="/">All sessions</Link>
          </Actions>
        </Card>
      )}
      {asking && <ApprovalCard key={asking.id} approval={asking} onDone={() => onAnswered(asking.id)} />}
      {eliciting && <ElicitationCard key={eliciting.id} sessionId={id} request={eliciting} onDone={() => onAnswered(eliciting.id)} />}
      {children}
      {(concluded || armed) && <div className={styles.hints}>{concluded ? "This session has ended." : "Press Esc again to cancel"}</div>}
    </>
  );
}
