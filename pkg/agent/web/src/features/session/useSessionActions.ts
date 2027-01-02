import { useNavigate } from "react-router";
import { api } from "../../lib/api";
import { markClosed } from "../../lib/closed";
import { download } from "../../lib/dom";
import { oneLine, pages, parseSubmission } from "../../lib/text";
import type { ChatImage, McpPrompt } from "../../lib/types";
import { confirmDialog, promptDialog } from "../../ui/Ask";
import type { SessionPage } from "./useSessionPage";

// Everything the reader can ask of the session, by button, key or command.
export function useSessionActions(page: SessionPage) {
  const { id, meta, timeline, dispatch, setMeta, setInfo, rejoin, end, onChange } = page;
  const { setMessage, setOpen, thinking, setThinking, thinkingLevels, setArmed, composer } = page;
  const { live, running, child, closed, closable, parentId, agents } = page;
  const { policy, policies } = timeline;
  const navigate = useNavigate();

  const fail = (e: unknown) => setMessage({ text: (e as Error).message, error: true });

  const cancel = () => {
    setArmed(false);
    api.cancel(id).catch(fail);
  };

  const choosePolicy = (name: string) =>
    api.setPolicy(id, name).then((output) => {
      setInfo(output);
      dispatch({ type: "policy", policy: output.active_policy ?? name, policies: output.available_policies ?? policies });
    }, fail);
  const cyclePolicy = () => {
    if (!live) return;
    if (meta?.agent_kind === "experience_loop") return setMessage({ text: "A learning loop always runs under its built-in policy.", error: false });
    const next = policies[(policies.indexOf(policy) + 1) % policies.length];
    if (next && next !== policy) void choosePolicy(next);
  };
  const cycleThinking = () => {
    if (child) return;
    if (!thinkingLevels.length) return setMessage({ text: "The current model does not support configurable thinking.", error: false });
    setThinking(thinkingLevels[(thinkingLevels.indexOf(thinking) + 1) % thinkingLevels.length]);
  };

  const pickModel = () => {
    if (child) return setMessage({ text: "Switch models from the caller session.", error: false });
    if (running) return setMessage({ text: "The model cannot be switched while a turn runs.", error: false });
    api.models().then((models) => setOpen({ kind: "models", models }), fail);
  };
  const setModel = (provider: string, model: string) =>
    api.setModel(id, provider, model).then((output) => {
      setInfo(output);
      setMeta(output);
      setThinking(null);
      setMessage({ text: `Model switched to ${output.model} @ ${output.provider}`, error: false });
      onChange();
    }, fail);

  const rename = async (name: string) => {
    const next = (name || (await promptDialog({ title: "Rename session", action: "Rename", value: meta?.name ?? "" })) || "").trim();
    if (!next) return;
    api.renameSession(id, next).then((renamed) => {
      setMeta(renamed);
      setMessage({ text: `Session renamed to ${renamed.name}`, error: false });
      onChange();
    }, fail);
  };
  const compact = () => {
    if (child) return setMessage({ text: "Manual compaction is unavailable for this agent.", error: false });
    setMessage(undefined);
    api.compact(id).catch(fail);
  };
  const report = () => {
    setMessage({ text: "Building report…", error: false });
    api.report(id).then((html) => {
      const url = URL.createObjectURL(new Blob([html], { type: "text/html" }));
      const stamp = new Date().toISOString().replace(/[-:]/g, "").replace("T", "-").slice(0, 15);
      download(`infai-report-${id}-${stamp}.html`, url);
      setTimeout(() => URL.revokeObjectURL(url), 10_000);
      setMessage({ text: "Report downloaded.", error: false });
    }, fail);
  };
  const close = () => {
    if (child) return setMessage({ text: "Close the caller session to stop its agents.", error: false });
    if (!closable) return;
    setMessage(undefined);
    end(api.closeSession).then(() => {
      // Its agents closed with it; following a link must not bring one back.
      agents.forEach((a) => markClosed(a.id));
      onChange();
    }, fail);
  };
  const remove = async () => {
    if (parentId) return setMessage({ text: "A child session is deleted along with its caller.", error: false });
    const sure = await confirmDialog({
      title: "Delete session",
      message: `Delete session "${meta?.name || id.slice(-8)}" and its history? This cannot be undone.`,
      action: "Delete",
      danger: true,
    });
    if (!sure) return;
    end(api.removeSession).then(() => {
      onChange();
      navigate("/");
    }, fail);
  };

  const branch = (eventId: string, label: string) =>
    api.branch(id, eventId).then(() => {
      setMessage({ text: `Branch selected at "${oneLine(label, 80)}"`, error: false });
      rejoin();
    }, fail);

  const renderPrompt = (prompt: McpPrompt, args: Record<string, string>) =>
    api.renderPrompt(id, prompt.server, prompt.name, args).then(
      (messages) => composer.current?.set(messages.map((m) => m.content ?? "").join("\n\n")),
      fail,
    );

  const runCommand = (name: string, arg = "") => {
    if (pages[name]) return void navigate(pages[name]);
    if (name === "/delete") return void remove();
    if (closed) return setMessage({ text: "Reopen the session first.", error: false });
    if (name === "/model") pickModel();
    else if (name === "/rename") void rename(arg);
    else if (name === "/compact") compact();
    else if (name === "/timeline") setOpen({ kind: "branches" });
    else if (name === "/report") report();
    else if (name === "/stats") setOpen({ kind: "stats" });
    else if (name === "/close") close();
  };

  const send = async (text: string, images: ChatImage[]) => {
    setMessage(undefined);
    const submission = parseSubmission(text, timeline.prompts, images.length > 0);
    if (submission.kind === "command") {
      runCommand(submission.name, submission.arg);
      return true;
    }
    if (submission.kind === "prompt") {
      if (submission.missing) setOpen({ kind: "prompt", prompt: submission.prompt, preset: submission.args });
      else void renderPrompt(submission.prompt, submission.args);
      return true;
    }
    if (submission.kind === "error") {
      setMessage({ text: submission.message, error: true });
      return false;
    }
    // crypto.randomUUID needs a secure context, which a remote http host is not.
    const clientMessageId = `web-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
    dispatch({ type: "sent", prompt: { clientMessageId, text } });
    try {
      await api.chat(id, submission.text, clientMessageId, images.length ? images : undefined, thinking);
      return true;
    } catch (e) {
      dispatch({ type: "unsent", clientMessageId });
      fail(e);
      return false;
    }
  };

  return { cancel, choosePolicy, cyclePolicy, cycleThinking, pickModel, setModel, rename, compact, report, close, remove, branch, renderPrompt, runCommand, send };
}

export type SessionActions = ReturnType<typeof useSessionActions>;
