import { parsePairs } from "./pairs.ts";
import type { McpProbe, McpServer, McpServerInput } from "./types.ts";

export const http = "streamable-http";

export function tokenState(server: McpServer) {
  if (server.auth !== "oauth") return "";
  if (!server.has_token) return "no token — authorize it";
  if (!server.token_expiry) return "token, no expiry";
  const left = Date.parse(server.token_expiry) - Date.now();
  if (left <= 0) return "token expired — authorize it";
  const minutes = Math.floor(left / 60_000);
  const rest = minutes >= 1440 ? `${Math.floor(minutes / 1440)}d` : minutes >= 60 ? `${Math.floor(minutes / 60)}h` : `${minutes}m`;
  return `token expires ${new Date(server.token_expiry).toLocaleString()} (${rest} left)`;
}

export const found = (p: McpProbe) =>
  p.reason
    ? `${p.server} could not be reached: ${p.reason}`
    : p.tools + p.prompts + p.resources === 0
      ? `${p.server} offered no tools, prompts or resources`
      : `${p.server}: ${p.tools} tools, ${p.prompts} prompts, ${p.resources} resources`;

// The server form's fields as a request; throws on what the server would refuse.
export function serverInput(data: FormData, name: string, transport: string, oauth: boolean, credential: string): McpServerInput {
  const value = (key: string) => String(data.get(key) ?? "").trim();
  const input: McpServerInput = { name, config: { type: transport } };
  const config = input.config;
  if (transport === http) {
    config.url = value("url");
    const timeout = value("timeout");
    if (timeout) {
      if (!/^\d+$/.test(timeout)) throw new Error("the timeout must be a non-negative whole number of seconds");
      config.timeoutSeconds = Number(timeout);
    }
    if (oauth) config.oauth = {};
    else if (credential === "bearerToken") config.bearerToken = value("bearer") || undefined;
    else if (credential === "headers") {
      config.headers = parsePairs(value("headers"));
      if (data.get("clear_headers")) input.clear_headers = true;
    }
  } else {
    config.command = value("command");
    // One argument per line keeps arguments that contain spaces.
    const args = String(data.get("args")).split(/\r?\n/).filter((a) => a !== "");
    if (args.length) config.args = args;
    config.env = parsePairs(value("env"));
    if (data.get("clear_env")) input.clear_env = true;
  }
  return input;
}
