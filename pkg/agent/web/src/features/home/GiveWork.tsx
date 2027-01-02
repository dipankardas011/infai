import { Advanced } from "../../ui/Advanced";
import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { api } from "../../lib/api";
import { unmarkClosed } from "../../lib/closed";
import { defaultProject, folderName, isChild, isConcluded, label, nameFrom, newProject, recentFolders } from "../../lib/home";
import { nilId, parseSubmission } from "../../lib/text";
import type { Model, Project, SessionSummary } from "../../lib/types";
import { Button } from "../../ui/Button";
import { Field } from "../../ui/Field";
import { Icon } from "../../ui/Icon";
import { Menu } from "../../ui/Menu";
import { Notice } from "../../ui/Notice";
import { Select } from "../../ui/Select";
import { TextArea, TextInput } from "../../ui/TextInput";
import styles from "./GiveWork.module.css";

const modelKey = (provider: string, model: string) => JSON.stringify([provider, model]);

export function GiveWork({
  sessions,
  projects,
  ready,
  startDir,
  onChange,
}: {
  sessions: SessionSummary[];
  projects: Project[];
  ready: boolean;
  startDir: string;
  onChange: () => void;
}) {
  const navigate = useNavigate();
  const [text, setText] = useState("");
  const [target, setTarget] = useState("");
  // Created here but possibly not in the list yet.
  const [created, setCreated] = useState<{ id: string; name: string }>();
  const [models, setModels] = useState<Model[]>();
  const [model, setModel] = useState("");
  const [cwd, setCwd] = useState(startDir);
  const [chosenProject, setProject] = useState("");
  const [projectName, setProjectName] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [sending, setSending] = useState(false);
  const busy = useRef(false);
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    api.models().then(
      (all) => setModels(all.sort((a, b) => modelKey(a.provider_name, a.model_name).localeCompare(modelKey(b.provider_name, b.model_name)))),
      (e: Error) => setError(e.message),
    );
    return () => {
      mounted.current = false;
    };
  }, []);
  // Defaults are taken once, so that a refreshed list cannot change them.
  useEffect(() => {
    if (ready) setCwd((current) => current || (recentFolders(sessions)[0] ?? ""));
  }, [ready]);
  useEffect(() => {
    if (!ready || !models?.length) return;
    const last = sessions.find((s) => models.some((m) => m.provider_name === s.provider && m.model_name === s.model));
    setModel((current) => current || (last ? modelKey(last.provider, last.model) : modelKey(models[0].provider_name, models[0].model_name)));
  }, [ready, models]);

  const targets = sessions
    .filter((s) => (!s.parent_id || s.parent_id === nilId) && !isChild(s) && !isConcluded(s))
    .map((s) => ({ id: s.id, name: label(s) }));
  if (created && !targets.some((t) => t.id === created.id)) targets.unshift(created);
  const into = targets.some((t) => t.id === target) ? target : "";
  const project = chosenProject || defaultProject(cwd, projects, sessions);
  const newName = projectName ?? folderName(cwd);

  const folders = recentFolders(sessions);

  const create = async () => {
    if (!cwd.startsWith("/")) throw new Error("Set the workspace folder to an absolute path.");
    if (!model) throw new Error("No model is selected.");
    if (project === newProject && !newName.trim()) throw new Error("Name the new project.");
    const [provider, modelName] = JSON.parse(model) as [string, string];
    const session = await api.create({
      provider,
      model: modelName,
      cwd,
      name: name.trim() || nameFrom(text),
      ...(project === newProject ? { new_project_name: newName } : { project_id: project }),
    });
    // From here a retry sends into this session instead of creating another.
    setCreated({ id: session.id, name: label(session) });
    setTarget(session.id);
    onChange();
    return session.id;
  };

  const submit = async () => {
    if (!text.trim() || busy.current) return;
    busy.current = true;
    setSending(true);
    setError("");
    try {
      const submission = parseSubmission(text, [], false);
      if (submission.kind !== "message") throw new Error("Slash commands work inside a session. Open one first.");
      let id = into;
      if (!id) id = await create();
      else if (sessions.some((s) => s.id === id && !s.active)) await api.load(id);
      unmarkClosed(id);
      await api.chat(id, submission.text);
      if (mounted.current) navigate(`/sessions/${id}`);
    } catch (e) {
      setError((e as Error).message);
      busy.current = false;
      setSending(false);
    }
  };

  return (
    <form
      className={styles.give}
      aria-label="Give work"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <div className={styles.head}>
        <label className={styles.name}>
          <span>{into ? "Continues" : "Session name"}</span>
          {into ? (
            <b>{targets.find((t) => t.id === into)!.name}</b>
          ) : (
            <TextInput
              bare
              data-testid="work-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={70}
              disabled={sending}
              placeholder={nameFrom(text) || "Taken from your message"}
            />
          )}
        </label>
        <Advanced text={text} change={setText} disabled={sending} />
        <Select size="sm" data-testid="work-target" aria-label="Send to" value={into} onChange={(e) => setTarget(e.target.value)} disabled={sending}>
          <option value="">New session</option>
          {targets.map((t) => (
            <option key={t.id} value={t.id}>
              Continue: {t.name}
            </option>
          ))}
        </Select>
      </div>
      <TextArea
        bare
        data-testid="work-input"
        aria-label="Work"
        rows={Math.max(3, Math.min(10, text.split("\n").length))}
        placeholder="What work do you want done?"
        value={text}
        readOnly={sending}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
          e.preventDefault();
          void submit();
        }}
      />
      <div className={styles.foot}>
        {!into && (
          <>
            <Field label="Project">
              <Select value={project} onChange={(e) => setProject(e.target.value)}>
                <option value={newProject}>+ new project</option>
                {[...projects]
                  .sort((a, b) => a.name.localeCompare(b.name))
                  .map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
              </Select>
            </Field>
            {project === newProject && (
              <Field label="Project name">
                <TextInput value={newName} onChange={(e) => setProjectName(e.target.value)} maxLength={70} />
              </Field>
            )}
            <Field label="Folder (cwd)">
              <div className={styles.folder}>
                <TextInput data-testid="work-folder" value={cwd} onChange={(e) => setCwd(e.target.value)} placeholder="/absolute/path" title="Type a path, or pick a previous one with the folder button" />
                {folders.length > 0 && <Menu plain icon="folder" label="Previous folders" items={folders.map((folder) => ({ label: folder, run: () => setCwd(folder) }))} />}
              </div>
            </Field>
            <Field label="Model">
              <Select value={model} onChange={(e) => setModel(e.target.value)}>
                {models?.map((m) => (
                  <option key={modelKey(m.provider_name, m.model_name)} value={modelKey(m.provider_name, m.model_name)}>
                    {m.provider_name}/{m.model_name}
                  </option>
                ))}
              </Select>
            </Field>
          </>
        )}
        <Button type="submit" variant="primary" className={styles.start} disabled={sending || !ready}>
          {sending ? "Starting…" : "Start"} {!sending && <Icon name="enter" />}
        </Button>
      </div>
      {models?.length === 0 && !into && (
        <Notice error>
          No model is configured. <Link to="/providers">Log in to a provider</Link>.
        </Notice>
      )}
      {error && (
        <Notice error role="alert">
          {error}
        </Notice>
      )}
    </form>
  );
}
