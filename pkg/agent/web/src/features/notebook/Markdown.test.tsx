import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { Markdown } from "./Markdown";

describe("Markdown", () => {
  it("never turns model text into live markup", () => {
    const html = renderToStaticMarkup(
      <Markdown text={"<img src=x onerror=alert(1)>\n\n<script>alert(2)</script>\n\n[a](javascript:alert(3)) ![p](https://evil.example/?q=1)"} />,
    );
    expect(html).not.toMatch(/<(img|script)/);
    expect(html).not.toContain("javascript:");
  });
});
