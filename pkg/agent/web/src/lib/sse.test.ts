import { describe, expect, it } from "vitest";
import { createSSEParser } from "./sse";

function parse(chunks: string[]) {
  const out: string[] = [];
  const feed = createSSEParser((data) => out.push(data));
  chunks.forEach(feed);
  return out;
}

describe("createSSEParser", () => {
  const stream = 'data: {"a":1}\n\ndata: {"b":"x\\ny"}\n\n';
  const want = ['{"a":1}', '{"b":"x\\ny"}'];

  it("survives a split at every position", () => {
    for (let i = 0; i <= stream.length; i++) {
      expect(parse([stream.slice(0, i), stream.slice(i)])).toEqual(want);
    }
  });

  it("survives one character at a time", () => {
    expect(parse([...stream])).toEqual(want);
  });

  it("handles CRLF, comments and multi-line data", () => {
    expect(parse([": ping\r\n\r\ndata: one\r", "\ndata:two\r\n\r\n"])).toEqual(["one\ntwo"]);
  });

  it("holds back an unterminated event", () => {
    expect(parse(["data: half\n"])).toEqual([]);
  });
});
