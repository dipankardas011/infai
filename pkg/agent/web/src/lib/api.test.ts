import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "./api";

describe("api", () => {
  afterEach(() => vi.unstubAllGlobals());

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
