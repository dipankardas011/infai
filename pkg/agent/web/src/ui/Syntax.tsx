import { memo, useEffect, useState, type ReactNode } from "react";
import type { LanguageSupport } from "@codemirror/language";
import { classHighlighter, highlightTree } from "@lezer/highlight";

export const Syntax = memo(function Syntax({ language, text }: { language: string; text: string }) {
  const [loaded, setLoaded] = useState<{ name: string; support: LanguageSupport }>();
  const name = text.length <= 50000 ? language.toLowerCase() : "";
  useEffect(() => {
    if (!name) return;
    let active = true;
    import("@codemirror/language-data").then(async ({ languages }) => {
      const match = languages.find((lang) => lang.alias.includes(name) || lang.extensions.includes(name));
      const support = await match?.load();
      if (active && support) setLoaded({ name, support });
    }).catch(() => {}); // A stale chunk after a UI upgrade still leaves readable code.
    return () => { active = false; };
  }, [name]);

  if (loaded?.name !== name) return text;
  const parts: ReactNode[] = [];
  let cursor = 0;
  highlightTree(loaded.support.language.parser.parse(text), classHighlighter, (from, to, classes) => {
    if (from > cursor) parts.push(text.slice(cursor, from));
    parts.push(<span key={from} className={classes}>{text.slice(from, to)}</span>);
    cursor = to;
  });
  return <>{parts}{text.slice(cursor)}</>;
});
