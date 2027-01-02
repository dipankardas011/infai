import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";

const approval = { id: "a", session_id: "s", fingerprint: "f", tool_call: { id: "c", function: { name: "bash", arguments: "{}" } } };
const done = 'data: {"status":"complete"}\n\n';

// [call, method, url, JSON body]
const contract: [() => Promise<unknown>, string, string, unknown?][] = [
  [() => api.providerAuthMethods("p"), "GET", "/v1/providers/p/auth-methods"],
  [() => api.providerLogin({ provider_id: "p", method: "api_key", credential: "k" }), "POST", "/v1/providers/login", { provider_id: "p", method: "api_key", credential: "k" }],
  [() => api.providerLogout({ provider_id: "p" }), "POST", "/v1/providers/logout", { provider_id: "p" }],
  [() => api.models(), "GET", "/v1/models"],
  [() => api.policies(), "GET", "/v1/policies"],
  [() => api.createPolicy({ name: "n", policy: { bash: "deny" } }), "POST", "/v1/policies", { name: "n", policy: { bash: "deny" } }],
  [() => api.removePolicy("n"), "DELETE", "/v1/policies/n"],
  [() => api.mcpServers(), "GET", "/v1/mcp/servers"],
  [() => api.addMcpServer({ name: "m", config: { type: "stdio" } }), "POST", "/v1/mcp/servers", { name: "m", config: { type: "stdio" } }],
  [() => api.editMcpServer("m", { name: "m", config: { type: "stdio" } }), "PUT", "/v1/mcp/servers/m", { name: "m", config: { type: "stdio" } }],
  [() => api.removeMcpServer("m"), "DELETE", "/v1/mcp/servers/m"],
  [() => api.probeMcpServer("m"), "POST", "/v1/mcp/servers/m/probe", {}],
  [() => api.loginMcpServer("m"), "POST", "/v1/mcp/servers/m/login"],
  [() => api.browserStatus(), "GET", "/v1/browser/status"],
  [() => api.persona(), "GET", "/v1/persona"],
  [() => api.setPersona({ persona: "x" }), "POST", "/v1/persona", { persona: "x" }],
  [() => api.projects(), "GET", "/v1/projects"],
  [() => api.renameProject("i", "n"), "POST", "/v1/projects/i/rename", { name: "n" }],
  [() => api.create({ provider: "p", model: "m", cwd: "/", name: "" }), "POST", "/v1/sessions", { provider: "p", model: "m", cwd: "/", name: "" }],
  [() => api.sessions(), "GET", "/v1/sessions"],
  [() => api.identities(), "GET", "/v1/sessions/identities"],
  [() => api.identities(["a", "b"]), "GET", "/v1/sessions/identities?ids=a&ids=b"],
  [() => api.session("s"), "GET", "/v1/sessions/s"],
  [() => api.identity("s"), "GET", "/v1/sessions/s/identity"],
  [() => api.timeline("s"), "GET", "/v1/sessions/s/timeline"],
  [() => api.report("s"), "GET", "/v1/sessions/s/report"],
  [() => api.branch("s", "e"), "POST", "/v1/sessions/s/timeline/branch", { event_id: "e" }],
  [() => api.load("s"), "POST", "/v1/sessions/s/load", {}],
  [() => api.renameSession("s", "n"), "POST", "/v1/sessions/s/rename", { name: "n" }],
  [() => api.setModel("s", "p", "m"), "POST", "/v1/sessions/s/model", { provider: "p", model: "m" }],
  [() => api.setPolicy("s", "n"), "POST", "/v1/sessions/s/policy", { policy: "n" }],
  [() => api.chat("s", "hi", "c", undefined, "low"), "POST", "/v1/sessions/s/chat", { prompt: "hi", client_message_id: "c", thinking: "low" }],
  [() => api.cancel("s"), "POST", "/v1/sessions/s/cancel", {}],
  [() => api.approve(approval, "deny_with_reason", "no"), "POST", "/v1/sessions/s/approvals/a", { req_id: "a", fingerprint: "f", decision: "deny_with_reason", reason: "no" }],
  [() => api.approve(approval, "deny_with_reason", { wrong: "w" }), "POST", "/v1/sessions/s/approvals/a", { req_id: "a", fingerprint: "f", decision: "deny_with_reason", guidance: { wrong: "w" } }],
  [() => api.elicit("s", "e", "accept", { a: 1 }), "POST", "/v1/sessions/s/elicitations/e", { action: "accept", content: { a: 1 } }],
  [() => api.renderPrompt("s", "srv", "p", { a: "1" }), "POST", "/v1/sessions/s/prompts", { server: "srv", name: "p", arguments: { a: "1" } }],
  [() => api.compact("s"), "POST", "/v1/sessions/s/compact", {}],
  [() => api.removeSession("s"), "DELETE", "/v1/sessions/s"],
  [() => api.closeSession("s"), "POST", "/v1/sessions/s/close"],
];

describe("api", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("has a case for every method", () => {
    const called = new Set(contract.map(([call]) => /api\)?\.(\w+)\(/.exec(String(call))?.[1] ?? /\.(\w+)\(/.exec(String(call))?.[1]));
    expect([...called].sort()).toEqual(Object.keys(api).sort());
  });

  it.each(contract)("%s", async (call, method, url, body) => {
    const fetch = vi.fn(async (_url: string, init?: RequestInit) =>
      new Response(url.endsWith("/login") ? done : init?.method === "DELETE" ? null : "{}", { status: init?.method === "DELETE" ? 204 : 200 }),
    );
    // list endpoints map over an array
    if (method === "GET" && /(auth-methods|models|servers|projects|sessions|identities[^/]*)$/.test(url)) {
      fetch.mockImplementation(async () => new Response("[]"));
    }
    vi.stubGlobal("fetch", fetch);
    await call();
    const [gotURL, init] = fetch.mock.calls[0];
    expect([init?.method, gotURL]).toEqual([method, url]);
    expect(init?.body === undefined ? undefined : JSON.parse(init.body as string)).toEqual(body);
  });

  it("reports the server's error message and status", async () => {
    vi.stubGlobal("fetch", async () => new Response('{"error":"nope"}', { status: 409 }));
    await expect(api.cancel("s")).rejects.toMatchObject({ message: "nope", status: 409 });
  });

  it("reads a missing persona as false", async () => {
    vi.stubGlobal("fetch", async () => new Response(null, { status: 404 }));
    await expect(api.persona()).resolves.toBe(false);
  });

  it("fails a login stream that fails or ends early", async () => {
    vi.stubGlobal("fetch", async () => new Response('data: {"status":"failed","error":"denied"}\n\n'));
    await expect(api.loginMcpServer("m")).rejects.toThrow("denied");
    vi.stubGlobal("fetch", async () => new Response('data: {"status":"pending"}\n\n'));
    await expect(api.providerLogin({ provider_id: "p", method: "oauth2" })).rejects.toThrow("ended before");
  });
});
