import { useCallback, useEffect, useReducer, useRef, useState } from "react";
import { ApiError, api, joinStream } from "../../lib/api";
import { isMarkedClosed, markClosed, unmarkClosed } from "../../lib/closed";
import { emptyTimeline, reduce } from "../../lib/timeline";
import type { SessionInfo, SessionMeta, SessionView, StreamEvent } from "../../lib/types";

export type Connection = "connecting" | "live" | "reconnecting" | "failed" | "closed";

// "here": this tab closed it. "elsewhere": the server stopped holding it.
export type Closed = "" | "here" | "elsewhere";

class StreamDataError extends Error {}

function parseStream<T>(data: string): T {
  try {
    return JSON.parse(data) as T;
  } catch {
    throw new StreamDataError("The session stream sent unreadable data.");
  }
}

// Follows one session for as long as the component is mounted; mount it keyed by
// id. A reload or a dropped stream rejoins and starts from a fresh snapshot.
export function useSession(id: string) {
  const [timeline, dispatch] = useReducer(reduce, emptyTimeline);
  const [meta, setMeta] = useState<SessionMeta | null>(null);
  const [info, setInfo] = useState<SessionInfo | null>(null);
  const [connection, setConnection] = useState<Connection>("connecting");
  const [problem, setProblem] = useState("");
  const [closed, setClosed] = useState<Closed>(() => (isMarkedClosed(id) ? "here" : ""));
  const [generation, setGeneration] = useState(0);
  const loading = useRef<Promise<unknown>>(Promise.resolve());

  useEffect(() => {
    if (closed) {
      setConnection("closed");
      return;
    }
    setConnection((current) => (current === "live" ? "reconnecting" : "connecting"));
    const controller = new AbortController();
    let queue: StreamEvent[] = [];
    let frame = 0;
    // One render per frame however fast tokens arrive.
    const flush = () => {
      frame = 0;
      const events = queue;
      queue = [];
      dispatch({ type: "events", events });
    };

    const follow = async () => {
      let delay = 500;
      // The server only streams loaded sessions and forgets them on restart.
      // Loading again after a plain end of stream would reopen a session that
      // another client has just closed.
      let mayLoad = true;
      while (!controller.signal.aborted) {
        const stream = new AbortController();
        const abort = () => stream.abort();
        controller.signal.addEventListener("abort", abort);
        try {
          if (mayLoad) {
            const load = api.load(id);
            loading.current = load.catch(() => {});
            const output = await load;
            if (controller.signal.aborted) return;
            setInfo(output);
          }
          let first = true;
          await joinStream(id, stream.signal, (data) => {
            if (first) {
              first = false;
              mayLoad = false;
              delay = 500;
              const view: SessionView = parseStream<SessionView>(data);
              queue = [];
              setMeta(view.meta);
              setConnection("live");
              setProblem("");
              dispatch({ type: "view", view });
              return;
            }
            const event: StreamEvent = parseStream<StreamEvent>(data);
            // We fell behind and were dropped: only a new snapshot is complete.
            if (event.delta_kind === "subscriber_gap") {
              stream.abort();
              return;
            }
            queue.push(event);
            frame ||= requestAnimationFrame(flush);
          });
        } catch (error) {
          if (controller.signal.aborted) return;
          if (error instanceof StreamDataError) {
            setProblem(error.message);
            setConnection("failed");
            return;
          }
          if (!stream.signal.aborted) {
            setProblem(error instanceof Error ? error.message : String(error));
            const status = error instanceof ApiError ? error.status : 0;
            // The server went away, so it may have forgotten the session.
            if (status === 0 || status >= 500) mayLoad = true;
            else if (status === 404 && !mayLoad) {
              setClosed("elsewhere");
              return;
            } else if (status !== 409) {
              // 409 is the two-client limit, which clears when one leaves.
              setConnection("failed");
              return;
            }
          }
        } finally {
          controller.signal.removeEventListener("abort", abort);
        }
        if (controller.signal.aborted) return;
        setConnection("reconnecting");
        await new Promise((resolve) => setTimeout(resolve, delay));
        delay = Math.min(delay * 2, 5000);
      }
    };
    void follow();

    return () => {
      controller.abort();
      cancelAnimationFrame(frame);
    };
  }, [id, closed, generation]);

  // A fresh snapshot, for changes the stream does not announce.
  const rejoin = useCallback(() => setGeneration((n) => n + 1), []);

  const reopen = useCallback(() => {
    unmarkClosed(id);
    setProblem("");
    setClosed("");
    rejoin();
  }, [id, rejoin]);

  // Stops following first: a dropped stream must not load the session again.
  const end = useCallback(
    async (request: (id: string) => Promise<unknown>) => {
      const before = closed;
      markClosed(id);
      setClosed("here");
      try {
        await loading.current;
        await request(id);
      } catch (error) {
        if (error instanceof ApiError && error.status === 404) return;
        if (!before) unmarkClosed(id);
        setClosed(before);
        throw error;
      }
    },
    [id, closed],
  );

  return { timeline, dispatch, meta, setMeta, info, setInfo, connection, problem, closed, rejoin, reopen, end };
}
