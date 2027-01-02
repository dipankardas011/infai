import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { ConnectionError, Splash, SPLASH_MS } from "./Splash";

describe("boot screen", () => {
  it("shows the infaiw mark for the two second splash", () => {
    expect(SPLASH_MS).toBe(2000);
    const html = renderToStaticMarkup(<Splash />);
    expect(html).toContain('data-testid="splash"');
    expect(html).toContain("infaiw");
    expect(html).toContain("Connecting to your local agent");
  });

  it("tells the user when the agent server cannot be reached", () => {
    const html = renderToStaticMarkup(
      <ConnectionError message="cannot reach the agent server at http://localhost:7000" onRetry={() => {}} />,
    );
    expect(html).toContain('data-testid="connection-error"');
    expect(html).toContain("reach the agent server");
    expect(html).toContain("cannot reach the agent server at http://localhost:7000");
    expect(html).toContain("Try again");
  });
});
