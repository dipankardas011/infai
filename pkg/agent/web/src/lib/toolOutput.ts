// What a tool returned, as it is read rather than as it is sent.
import { prettyJSON } from "./format.ts";
import type { ToolStatus } from "./types.ts";

export interface ToolOutput {
  text: string;
  // Of a command: actuators.BashResult.
  exitCode?: number;
  timedOut?: boolean;
  truncated?: boolean;
}

// Colours and cursor moves meant for a terminal.
const escapes = /\u001b\[[0-9;?]*[A-Za-z]/g;

export function readOutput(name: string, output: string): ToolOutput {
  if (name === "bash") {
    try {
      const result = JSON.parse(output);
      if (typeof result?.exit_code === "number" && typeof result.output === "string") {
        const text = result.output.replace(escapes, "").replace(/\n+$/, "");
        return { text, exitCode: result.exit_code, timedOut: !!result.timed_out, truncated: !!result.truncated };
      }
    } catch {
      // A command that never ran reports plain text.
    }
  }
  // Parsing would round an integer of more digits than a double holds.
  const json = /^\s*[[{]/.test(output) && !/\d{16}/.test(output);
  return { text: json ? prettyJSON(output) : output.replace(escapes, "") };
}

// The server calls every command that ran a success. tui/chat.go does the same.
export const outcome = (name: string, status: ToolStatus, output: string): ToolStatus =>
  status === "success" && readOutput(name, output).exitCode ? "error" : status;

export function exitWords({ exitCode, timedOut, truncated }: ToolOutput): string[] {
  return [exitCode !== undefined && `exit ${exitCode}`, timedOut && "timed out", truncated && "cut short by the tool"].filter((w) => typeof w === "string");
}
