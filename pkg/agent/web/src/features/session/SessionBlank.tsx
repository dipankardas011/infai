import { Link } from "react-router";
import type { Connection } from "./useSession";

// What the page says before anything is written on it.
export function SessionBlank({ connection, problem, closed, child }: { connection: Connection; problem: string; closed: boolean; child: boolean }) {
  if (connection === "connecting") return <p>Opening the notebook…</p>;
  if (connection === "failed")
    return (
      <>
        <h2>This page will not open.</h2>
        <p>{problem}</p>
        <Link to="/">Back to all sessions</Link>
      </>
    );
  if (closed) return <p>Reopen the session to read it.</p>;
  if (child) return <p>This agent has written nothing yet.</p>;
  return (
    <>
      <h2>A blank page.</h2>
      <p>Say what you want done. The first request becomes §1.</p>
      <p className="dim">
        <kbd>/</kbd> commands and skills · <kbd>#</kbd> resources · <kbd>Ctrl/Cmd+K</kbd> everything else
      </p>
    </>
  );
}
