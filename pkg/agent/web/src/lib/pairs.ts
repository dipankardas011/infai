// The TUI's pair rows: a name, "=", then the value, which may itself hold "=".
export function parsePairs(text: string): Record<string, string> | undefined {
  const pairs: Record<string, string> = {};
  for (const line of text.split("\n")) {
    if (!line.trim()) continue;
    const cut = line.indexOf("=");
    const name = line.slice(0, cut).trim();
    if (cut < 0 || !name) throw new Error(`"${line.trim()}" is not NAME=value`);
    pairs[name] = line.slice(cut + 1).trim();
  }
  return Object.keys(pairs).length ? pairs : undefined;
}
