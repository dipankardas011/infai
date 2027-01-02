import { type RefObject, useEffect } from "react";
import { isTyping } from "../../lib/keys";

// "/" searches; the arrows and j/k move between the sessions shown.
export function useHomeKeys(search: RefObject<HTMLInputElement | null>) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return;
      if (document.querySelector("[role=dialog], [role=menu]")) return;
      if (e.key === "/") search.current!.focus();
      else {
        const step = e.key === "j" || e.key === "ArrowDown" ? 1 : e.key === "k" || e.key === "ArrowUp" ? -1 : 0;
        const links = [...document.querySelectorAll<HTMLElement>("details[open] [data-session-link]")];
        if (!step || !links.length) return;
        const at = links.indexOf(document.activeElement as HTMLElement);
        links[at < 0 ? 0 : Math.max(0, Math.min(links.length - 1, at + step))].focus();
      }
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
}
