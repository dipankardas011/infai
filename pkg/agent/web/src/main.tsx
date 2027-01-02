import { useCallback, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Navigate, Route, Routes, useLocation, useNavigate, useParams } from "react-router";
import "./styles/tokens.css";
import "./styles/base.css";
import { api } from "./lib/api";
import type { Project, SessionSummary } from "./lib/types";
import { AskHost } from "./ui/Ask";
import { Browser } from "./features/browser/Browser";
import { Help } from "./features/help/Help";
import { Home } from "./features/home/Home";
import { LineMapPage } from "./features/linemap/LineMapPage";
import { Mcp } from "./features/mcp/Mcp";
import { Persona } from "./features/persona/Persona";
import { Policies } from "./features/policies/Policies";
import { Providers } from "./features/providers/Providers";
import { Session } from "./features/session/Session";
import { Palette } from "./features/shell/Palette";
import { ErrorToast, PersonaToast } from "./features/shell/Toasts";
import { TopBar } from "./features/shell/TopBar";

// `infaiw ui` passes its directory in the URL; keep it across route changes.
const fromURL = new URLSearchParams(location.search).get("cwd");
if (fromURL) sessionStorage.setItem("cwd", fromURL);
const startDir = sessionStorage.getItem("cwd") ?? "";

function SessionRoute(props: { sessions: SessionSummary[]; projects: Project[]; onChange: () => void }) {
  const { id } = useParams();
  return <Session key={id} id={id!} {...props} />;
}

function MapRoute(props: { sessions: SessionSummary[]; projects: Project[] }) {
  const { id } = useParams();
  return <LineMapPage key={id} id={id!} {...props} />;
}

function App() {
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [ready, setReady] = useState(false);
  const [error, setError] = useState("");
  const [switching, setSwitching] = useState(false);
  const [askPersona, setAskPersona] = useState(false);
  const { pathname, search } = useLocation();
  // Only the answer to the newest request counts.
  const asked = useRef(0);
  const navigate = useNavigate();

  const refresh = useCallback(() => {
    const request = ++asked.current;
    Promise.all([api.sessions(), api.projects()]).then(
      ([all, named]) => {
        if (request !== asked.current) return;
        const focused = document.activeElement as HTMLElement | null;
        flushSync(() => {
          setSessions(all);
          setProjects(named);
          setReady(true);
          setError("");
        });
        // Reordering the list moves elements, which drops their focus.
        if (focused?.isConnected && focused !== document.activeElement) focused.focus({ preventScroll: true });
      },
      (e: Error) => {
        if (request === asked.current) setError(`Cannot list sessions: ${e.message}`);
      },
    );
  }, []);

  useEffect(refresh, [refresh, pathname, switching]);
  useEffect(() => {
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") refresh();
    }, 5000);
    return () => clearInterval(timer);
  }, [refresh]);
  // As in the TUI, an error (an older server) leaves the user alone.
  useEffect(() => {
    if (!sessionStorage.getItem("persona-skipped")) api.persona().then((has) => setAskPersona(!has), () => {});
  }, []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const dialog = document.querySelector("[role=dialog]");
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        if (switching) setSwitching(false);
        else if (!dialog) setSwitching(true);
        return;
      }
      if (!e.altKey || e.ctrlKey || e.metaKey || dialog) return;
      if (e.code === "KeyN") navigate("/", { state: { focus: "work-input" } });
      else if (e.code === "KeyO") navigate("/", { state: { focus: "session-search" } });
      else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("focus", refresh);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("focus", refresh);
    };
  }, [refresh, switching, navigate]);

  const skipPersona = () => {
    sessionStorage.setItem("persona-skipped", "1");
    setAskPersona(false);
  };

  return (
    <>
      {!pathname.startsWith("/sessions/") && <TopBar />}
      <Routes>
        <Route path="/sessions/:id" element={<SessionRoute sessions={sessions} projects={projects} onChange={refresh} />} />
        <Route path="/sessions/:id/map" element={<MapRoute sessions={sessions} projects={projects} />} />
        <Route path="/sessions" element={<Navigate to={{ pathname: "/", search }} replace />} />
        <Route path="/providers" element={<Providers />} />
        <Route path="/mcp" element={<Mcp />} />
        <Route path="/policies" element={<Policies />} />
        <Route path="/browser" element={<Browser />} />
        <Route path="/persona" element={<Persona onSaved={() => setAskPersona(false)} />} />
        <Route path="/help" element={<Help />} />
        <Route path="*" element={<Home sessions={sessions} projects={projects} ready={ready} startDir={startDir} onChange={refresh} />} />
      </Routes>
      <AskHost />
      {error && <ErrorToast text={error} />}
      {askPersona && pathname === "/" && <PersonaToast onSkip={skipPersona} />}
      {switching && <Palette sessions={sessions} inSession={pathname.startsWith("/sessions/") && !pathname.endsWith("/map")} onClose={() => setSwitching(false)} />}
    </>
  );
}

createRoot(document.getElementById("root")!).render(
  <BrowserRouter>
    <App />
  </BrowserRouter>,
);
