import { useEffect } from "react";
import { Link, useNavigate } from "react-router";
import styles from "./ViewSwitch.module.css";

export function ViewSwitch({ id, view }: { id: string; view: "notebook" | "map" }) {
  const navigate = useNavigate();
  const path = `/sessions/${id}`;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.altKey || e.ctrlKey || e.metaKey || e.code !== "KeyL" || document.querySelector("[role=dialog]")) return;
      e.preventDefault();
      navigate(view === "map" ? path : `${path}/map`);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [navigate, path, view]);

  return (
    <nav className={styles.switch} data-testid="view-switch" aria-label="View" title="Alt+L">
      <Link to={path} aria-current={view === "notebook" ? "page" : undefined}>
        Notebook
      </Link>
      <Link to={`${path}/map`} aria-current={view === "map" ? "page" : undefined}>
        Line map
      </Link>
    </nav>
  );
}
