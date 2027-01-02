// JavaScript, as it reads the sources from disk and the project has no Node
// types; vitest hands over CSS modules already processed.
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const src = join(import.meta.dirname, "..");
const read = (ending) =>
  readdirSync(src, { recursive: true })
    .filter((path) => path.endsWith(ending))
    .map((path) => [path, readFileSync(join(src, path), "utf8")]);

const tokensPath = join("styles", "tokens.css");
const sheets = read(".css").filter(([path]) => path !== tokensPath);
const tokens = readFileSync(join(src, tokensPath), "utf8");

// The size everything else is relative to.
const root = "clamp(100%, 50% + 0.5vw, 150%)";

describe("type", () => {
  it("takes every font size and family from tokens.css", () => {
    expect(sheets.length).toBeGreaterThan(30);
    const wrong = [];
    for (const [path, css] of sheets) {
      for (const [, property, value] of css.matchAll(/(?<![\w-])(font(?:-size|-family)?):\s*([^;]+);/g)) {
        const size = /^(?:\d{3} )?var\(--text-\w+\)/.test(value) || value === root;
        const family = /var\(--(serif|italic|mono|display)\)$/.test(value);
        const right = property === "font" ? size && family : property === "font-size" ? size : family;
        if (!right) wrong.push(`${path}: ${property}: ${value}`);
      }
    }
    for (const [path, tsx] of read(".tsx")) if (/font(Size|Family)/.test(tsx)) wrong.push(path);
    expect(wrong).toEqual([]);
  });

  it("keeps Newsreader to what an agent wrote", () => {
    const notebook = join("features", "notebook", "/");
    const using = sheets.filter(([, css]) => /var\(--serif\)/.test(css)).map(([path]) => path);
    expect(using.length).toBeGreaterThan(0);
    expect(using.filter((path) => !path.startsWith(notebook))).toEqual([]);
  });

  it("uses only sizes that exist, and has none to spare", () => {
    // --text-2 is a colour.
    const names = (text, pattern) => [...new Set([...text.matchAll(pattern)].map((m) => m[1]))].filter((n) => n !== "--text-2").sort();
    const used = names(sheets.map(([, css]) => css).join("\n"), /var\((--text-\w+)\)/g);
    expect(used).toEqual(names(tokens, /(--text-\w+):/g));
  });
});
