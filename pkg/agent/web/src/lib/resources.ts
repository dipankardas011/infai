import type { Suggestion } from "./text.ts";
import type { McpResource } from "./types.ts";

const maxResources = 12;

// Subsequence match, tightest first, as the TUI's resource picker ranks.
export function matchResources(resources: McpResource[], query: string): Suggestion[] {
  const needle = query.toLowerCase();
  return resources
    .flatMap((resource) => {
      const uri = resource.uri.toLowerCase();
      let at = 0;
      let score = 0;
      for (const char of needle) {
        const found = uri.indexOf(char, at);
        if (found < 0) return [];
        score += found - at;
        at = found + 1;
      }
      return [{ resource, score }];
    })
    .sort((a, b) => a.score - b.score || a.resource.uri.length - b.resource.uri.length)
    .slice(0, maxResources)
    .map(({ resource }) => ({
      insert: `#${resource.uri} `,
      label: resource.name || resource.uri,
      help: [resource.uri, resource.mimeType].filter(Boolean).join(" · "),
    }));
}
