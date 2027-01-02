import type { TokenUsage } from "./types.ts";

export const taskMark = { pending: "○", in_progress: "◐", completed: "✓" };

export const contextTokens = (u: TokenUsage | null) =>
  u ? u.context_tokens || u.total_tokens || u.prompt_tokens + u.completion_tokens : 0;

export const count = (n: number) => (n >= 1000 ? `${(n / 1000).toFixed(n >= 100_000 ? 0 : 1)}k` : String(n));

const maxShown = 20_000;

export function clip(text: string) {
  return text.length > maxShown ? `${text.slice(0, maxShown)}\n… ${text.length - maxShown} more characters` : text;
}

export function prettyJSON(text: string) {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}
