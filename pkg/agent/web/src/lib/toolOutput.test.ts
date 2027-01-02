import { describe, expect, it } from "vitest";
import { exitWords, outcome, readOutput } from "./toolOutput";

const bash = (exit_code: number, output: string, more = {}) => JSON.stringify({ exit_code, output, ...more });

describe("tool output", () => {
  it("reads a command's result with its line breaks and without terminal colours", () => {
    expect(readOutput("bash", bash(0, "\u001b[32mok\u001b[39m a\nok b\n"))).toEqual({ text: "ok a\nok b", exitCode: 0, timedOut: false, truncated: false });
    expect(exitWords(readOutput("bash", bash(124, "", { timed_out: true, truncated: true })))).toEqual(["exit 124", "timed out", "cut short by the tool"]);
  });

  it("keeps what is not a command's result as it came", () => {
    expect(readOutput("bash", "blocked: dangerous command")).toEqual({ text: "blocked: dangerous command" });
    expect(readOutput("read", bash(1, "x")).exitCode).toBeUndefined();
    expect(readOutput("mcp_a_b", '{"a":1}').text).toBe('{\n  "a": 1\n}');
    expect(readOutput("mcp_a_b", '{"id":12345678901234567890}').text).toBe('{"id":12345678901234567890}');
  });

  it("calls a command that exits with an error failed", () => {
    expect(outcome("bash", "success", bash(1, ""))).toBe("error");
    expect(outcome("bash", "success", bash(0, ""))).toBe("success");
    expect(outcome("bash", "denied", "no")).toBe("denied");
    expect(outcome("read", "success", bash(1, ""))).toBe("success");
  });
});
