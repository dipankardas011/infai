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
import { ConnectionError, Splash, SPLASH_MS } from "./features/splash/Splash";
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
  const [boot, setBoot] = useState<"splash" | "ready" | "failed">("splash");
  const [bootError, setBootError] = useState("");
  const [switching, setSwitching] = useState(false);
  const [askPersona, setAskPersona] = useState(false);
  const { pathname, search } = useLocation();
  // Only the answer to the newest request counts.
  const asked = useRef(0);
  const booted = useRef(false);
  const navigate = useNavigate();

  const refresh = useCallback(() => {
    const request = ++asked.current;
    return Promise.all([api.sessions(), api.projects()]).then(
      ([all, named]) => {
        if (request !== asked.current) return { ok: true as const };
        const focused = document.activeElement as HTMLElement | null;
        flushSync(() => {
          setSessions(all);
          setProjects(named);
          setReady(true);
          setError("");
        });
        // Reordering the list moves elements, which drops their focus.
        if (focused?.isConnected && focused !== document.activeElement) focused.focus({ preventScroll: true });
        return { ok: true as const };
      },
      (e: Error) => {
        if (request === asked.current) setError(`Cannot list sessions: ${e.message}`);
        return { ok: false as const, error: e.message };
      },
    );
  }, []);

  // Keep the splash up for at least its full animation, while the first
  // connection is checked. A failed check gets a full error page, not a toast.
  useEffect(() => {
    let live = true;
    const started = Date.now();
    void refresh().then((result) => {
      const wait = Math.max(0, SPLASH_MS - (Date.now() - started));
      window.setTimeout(() => {
        if (!live) return;
        if (result.ok) setBoot("ready");
        else {
          setBootError(result.error);
          setBoot("failed");
        }
      }, wait);
    });
    return () => { live = false; };
  }, [refresh]);
  useEffect(() => {
    if (boot !== "ready") return;
    if (!booted.current) { booted.current = true; return; }
    void refresh();
  }, [refresh, pathname, switching, boot]);
  useEffect(() => {
    const timer = setInterval(() => {
      if (boot === "ready" && document.visibilityState === "visible") void refresh();
    }, 5000);
    return () => clearInterval(timer);
  }, [refresh, boot]);
  // As in the TUI, an error (an older server) leaves the user alone.
  useEffect(() => {
    if (boot !== "ready" || sessionStorage.getItem("persona-skipped")) return;
    api.persona().then((has) => setAskPersona(!has), () => {});
  }, [boot]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (boot !== "ready") return;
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
    const onFocus = () => { if (boot === "ready") void refresh(); };
    window.addEventListener("keydown", onKey);
    window.addEventListener("focus", onFocus);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("focus", onFocus);
    };
  }, [refresh, switching, navigate, boot]);

  const skipPersona = () => {
    sessionStorage.setItem("persona-skipped", "1");
    setAskPersona(false);
  };

  if (boot === "splash") return <Splash />;
  if (boot === "failed") return <ConnectionError message={bootError} onRetry={() => window.location.reload()} />;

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
