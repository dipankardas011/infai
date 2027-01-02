import type { iconPaths } from "./iconPaths.ts";

export type IconName = keyof typeof iconPaths;

// tui/modal.go agentKindMark
export function agentIcon(kind?: string): IconName {
  if (kind === "sidecar_loop") return "sidecar";
  if (kind === "experience_loop") return "brain";
  if (kind === "loop") return "loop";
  if (kind === "swarm") return "swarm";
  return "interactive";
}

// tui/learning_tools.go isMemoryTool
const memoryTools = new Set("learn_from_experience recall_memories inspect_memory current_staged_learnings clear_staged_learnings add_memory update_memory delete_memory get_memory add_experience delete_experience info_experience get_project_brief update_project_brief conclude_learnings search_similar_experiences search_similar_memories".split(" "));

// tui/chat.go toolMarker
export function toolIcon(name: string): IconName {
  if (name === "delegate_sidecar_loop" || name === "delegate_background_sidecar_loop") return "child";
  if (name.startsWith("mcp_")) return "plug";
  if (memoryTools.has(name)) return "brain";
  if (name === "websearch") return "search";
  if (name === "webfetch") return "fetch";
  return "tool";
}
