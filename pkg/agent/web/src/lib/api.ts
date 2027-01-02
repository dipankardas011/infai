// Relative imports carry their extension so plain Node can load this module.
import { createSSEParser } from "./sse.ts";
import type {
  Approval,
  BrowserStatus,
  ChatImage,
  ChatMessage,
  ElicitValues,
  LearningGuidance,
  LoginUpdate,
  McpProbe,
  McpServer,
  McpServerInput,
  Model,
  Policies,
  Project,
  ProviderAuthMethod,
  SessionDetail,
  SessionIdentity,
  SessionInfo,
  SessionMeta,
  SessionSummary,
  TimelineView,
} from "./types.ts";

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function check(response: Response): Promise<Response> {
  if (response.ok) return response;
  const body = await response.text();
  let message = body || response.statusText;
  try {
    message = JSON.parse(body).error ?? message;
  } catch {
    // Not a glue.ErrorResponse; keep the raw body.
  }
  throw new ApiError(response.status, message);
}

function init(method: string, body?: unknown, accept?: string, signal?: AbortSignal): RequestInit {
  const headers: Record<string, string> = {};
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (accept) headers.Accept = accept;
  return { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal };
}

async function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await check(await fetch(path, init(method, body)));
  const text = await response.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

const get = <T>(path: string) => send<T>("GET", path);
const post = <T>(path: string, body?: unknown) => send<T>("POST", path, body);
const list = <T>(path: string) => get<T[] | null>(path).then((all) => all ?? []);

const seg = encodeURIComponent;
const session = (id: string) => `/v1/sessions/${seg(id)}`;
const mcp = (name: string) => `/v1/mcp/servers/${seg(name)}`;

async function readEvents(response: Response, onData: (data: string) => void) {
  const reader = response.body!.pipeThrough(new TextDecoderStream()).getReader();
  const feed = createSSEParser(onData);
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return;
    feed(value);
  }
}

// One interactive login: progress arrives as events until complete or failed.
async function login(path: string, body: unknown, onUpdate?: (update: LoginUpdate) => void, signal?: AbortSignal) {
  const response = await check(await fetch(path, init("POST", body, "text/event-stream", signal)));
  let last: LoginUpdate | undefined;
  await readEvents(response, (data) => {
    last = JSON.parse(data) as LoginUpdate;
    onUpdate?.(last);
  });
  if (last?.status === "failed") throw new Error(last.error || "authentication failed");
  if (last?.status !== "complete") throw new Error("the login stream ended before it finished");
}

export const api = {
  providerAuthMethods: (providerId: string) => list<ProviderAuthMethod>(`/v1/providers/${seg(providerId)}/auth-methods`),
  providerLogin: (
    input: { provider_id: string; method: string; credential?: string },
    onUpdate?: (update: LoginUpdate) => void,
    signal?: AbortSignal,
  ) => login("/v1/providers/login", input, onUpdate, signal),
  providerLogout: (input: { provider_id: string }) => post<void>("/v1/providers/logout", input),
  models: () => list<Model>("/v1/models"),

  policies: () => get<Policies>("/v1/policies"),
  createPolicy: (input: { name: string; policy: Record<string, string> }) => post<Policies>("/v1/policies", input),
  removePolicy: (name: string) => send<Policies>("DELETE", `/v1/policies/${seg(name)}`),

  mcpServers: () => list<McpServer>("/v1/mcp/servers"),
  addMcpServer: (input: McpServerInput) => post<McpServer>("/v1/mcp/servers", input),
  editMcpServer: (name: string, input: McpServerInput) => send<McpServer>("PUT", mcp(name), input),
  removeMcpServer: (name: string) => send<void>("DELETE", mcp(name)),
  probeMcpServer: (name: string) => post<McpProbe>(`${mcp(name)}/probe`, {}),
  loginMcpServer: (name: string, onUpdate?: (update: LoginUpdate) => void, signal?: AbortSignal) =>
    login(`${mcp(name)}/login`, undefined, onUpdate, signal),

  browserStatus: () => get<BrowserStatus>("/v1/browser/status"),

  // The server answers with a bare status: 200 when a persona exists, else 404.
  persona: async () => {
    const response = await fetch("/v1/persona", init("GET"));
    if (response.status === 404) return false;
    await check(response);
    return true;
  },
  setPersona: (input: { persona: string }) => post<void>("/v1/persona", input),

  projects: () => list<Project>("/v1/projects"),
  renameProject: (id: string, name: string) => post<void>(`/v1/projects/${seg(id)}/rename`, { name }),

  create: (options: {
    provider: string;
    model: string;
    cwd: string;
    name: string;
    project_id?: string;
    new_project_name?: string;
  }) => post<SessionInfo>("/v1/sessions", options),
  sessions: () => list<SessionSummary>("/v1/sessions"),
  identities: (ids: string[] = []) => {
    const query = ids.map((id) => `ids=${seg(id)}`).join("&");
    return list<SessionIdentity>(`/v1/sessions/identities${query && `?${query}`}`);
  },
  session: (id: string) => get<SessionDetail>(session(id)),
  identity: (id: string) => get<{ name: string; agent_kind: string }>(`${session(id)}/identity`),
  timeline: (id: string) => get<TimelineView>(`${session(id)}/timeline`),
  report: async (id: string) => (await check(await fetch(`${session(id)}/report`, init("GET")))).text(),
  branch: (id: string, eventId: string) => post<unknown>(`${session(id)}/timeline/branch`, { event_id: eventId }),
  load: (id: string) => post<SessionInfo>(`${session(id)}/load`, {}),
  renameSession: (id: string, name: string) => post<SessionMeta>(`${session(id)}/rename`, { name }),
  setModel: (id: string, provider: string, model: string) => post<SessionInfo>(`${session(id)}/model`, { provider, model }),
  setPolicy: (id: string, name: string) => post<SessionInfo>(`${session(id)}/policy`, { policy: name }),
  chat: (id: string, prompt: string, clientMessageId?: string, images?: ChatImage[], thinking?: string) =>
    post<unknown>(`${session(id)}/chat`, { prompt, client_message_id: clientMessageId, images, thinking }),
  cancel: (id: string) => post<unknown>(`${session(id)}/cancel`, {}),
  // A string is the reason for a denied tool; an object guides a learning.
  approve: (approval: Approval, decision: string, guidance?: string | LearningGuidance) =>
    post<unknown>(`${session(approval.session_id)}/approvals/${seg(approval.id)}`, {
      req_id: approval.id,
      fingerprint: approval.fingerprint,
      decision,
      ...(typeof guidance === "string" ? { reason: guidance } : { guidance }),
    }),
  elicit: (id: string, elicitationId: string, action: string, content?: ElicitValues) =>
    post<unknown>(`${session(id)}/elicitations/${seg(elicitationId)}`, { action, content }),
  renderPrompt: (id: string, server: string, name: string, args?: Record<string, string>) =>
    post<ChatMessage[]>(`${session(id)}/prompts`, { server, name, arguments: args }),
  compact: (id: string) => post<SessionMeta>(`${session(id)}/compact`, {}),
  removeSession: (id: string) => send<void>("DELETE", session(id)),
  closeSession: (id: string) => post<void>(`${session(id)}/close`),
};

// Resolves when the server ends the stream.
export async function joinStream(id: string, signal: AbortSignal, onData: (data: string) => void) {
  const response = await check(await fetch(`${session(id)}/join-stream`, init("GET", undefined, "text/event-stream", signal)));
  await readEvents(response, onData);
}
