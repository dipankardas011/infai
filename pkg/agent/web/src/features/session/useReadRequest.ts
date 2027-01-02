import { useEffect } from "react";
import { useLocation, useNavigate } from "react-router";
import { sidecarAnswer } from "../../lib/map";
import type { UserItem } from "../../lib/notebook";
import { oneLine } from "../../lib/text";
import type { SessionPage } from "./useSessionPage";

// The line map asks for one request to be shown.
export function useReadRequest({ connection, timeline, transcript, setMessage }: SessionPage) {
  const navigate = useNavigate();
  const location = useLocation();
  const wanted = (location.state as { read?: { fromEnd: number; text: string } } | null)?.read;
  useEffect(() => {
    if (!wanted || connection !== "live" || !timeline.items.length) return;
    const requests = timeline.items.filter((item): item is UserItem => item.kind === "user" && !sidecarAnswer(item.text));
    // By place, checked by text: more may have been said since the map was drawn.
    const same = (item: (typeof requests)[number]) => oneLine(item.text, 60) === oneLine(wanted.text.replace(/ \[\d+ image\(s\)\]$/, ""), 60);
    const at = requests[requests.length - 1 - wanted.fromEnd];
    const found = at && same(at) ? at : requests.findLast(same);
    if (found) transcript.current?.show(found.id);
    else setMessage({ text: "That request is no longer on this page.", error: false });
    navigate(location.pathname, { replace: true });
  }, [wanted, connection, timeline.items.length]);
}
