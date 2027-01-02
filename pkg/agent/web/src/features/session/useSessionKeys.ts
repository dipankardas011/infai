import { useEffect } from "react";
import { inSelectList } from "../../lib/keys";
import { commandEvent } from "../../lib/text";
import type { SessionActions } from "./useSessionActions";
import type { SessionPage } from "./useSessionPage";

// TUI cancelArmTimeout.
const cancelArmMs = 10_000;

// Esc Esc, the Alt shortcuts, and commands picked in the palette.
export function useSessionKeys(page: SessionPage, actions: SessionActions) {
  const { armed, setArmed, running, child, closed, setOpen } = page;

  useEffect(() => {
    if (!armed) return;
    const timer = setTimeout(() => setArmed(false), cancelArmMs);
    return () => clearTimeout(timer);
  }, [armed]);
  useEffect(() => {
    if (!running) setArmed(false);
  }, [running]);

  useEffect(() => {
    const onCommand = (e: Event) => actions.runCommand((e as CustomEvent<string>).detail);
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.repeat || e.isComposing || document.querySelector("[role=dialog]")) return;
      if (e.key === "Escape") {
        if (!running || child || inSelectList(e.target)) return;
        e.preventDefault();
        if (armed) actions.cancel();
        else setArmed(true);
        return;
      }
      if (!e.altKey || e.ctrlKey || e.metaKey) return;
      // By position: Option on macOS changes the character.
      if (e.code === "KeyT") actions.cycleThinking();
      else if (e.code === "KeyM" && !closed) actions.pickModel();
      else if (e.code === "KeyS" && !closed) setOpen({ kind: "stats" });
      else if (e.code === "KeyW") actions.close();
      else return;
      e.preventDefault();
    };
    window.addEventListener(commandEvent, onCommand);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener(commandEvent, onCommand);
      window.removeEventListener("keydown", onKey);
    };
  });
}
