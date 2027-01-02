// Wire shapes of the agent server; each names the Go type it mirrors.

// contracts.SessionStatus
export type SessionStatus =
  | "idle"
  | "busy"
  | "waiting_approval"
  | "compacting"
  | "completed"
  | "max_iteration_exhausted"
  | "tombstone";

// contracts.ToolCall
export interface ToolCall {
  id: string;
  function: { name: string; arguments: string };
}

// contracts.ToolExecutionResult has no JSON tags, hence the Go field names.
export interface ToolResult {
  Status: ToolStatus;
  CallID: string;
  CallName: string;
  Output: string;
  Error: string;
}

export type ToolStatus = "success" | "denied" | "error";

// contracts.ApprovalRequest
export interface Approval {
  id: string;
  session_id: string;
  tool_call: ToolCall;
  fingerprint: string;
  expires_at?: string;
}

// contracts.LearningGuidance
export interface LearningGuidance {
  wrong: string;
  instead?: string;
}

// contracts.ElicitationRequest
export interface Elicitation {
  id: string;
  server: string;
  message: string;
  schema?: ElicitSchema;
}

export interface ElicitSchema {
  properties?: Record<string, ElicitProperty>;
  required?: string[];
}

export interface ElicitProperty {
  type?: string;
  title?: string;
  description?: string;
  required?: boolean;
  enum?: unknown[];
  enumNames?: string[];
  default?: unknown;
}

export type ElicitValues = Record<string, unknown>;

// contracts.ChildStatus
export interface ChildStatus {
  id: string;
  name?: string;
  agent_kind?: string;
  status?: SessionStatus;
}

// contracts.ImageInput; data is base64.
export interface ChatImage {
  name?: string;
  media_type: string;
  data: string;
}

// contracts.Artifact; data is base64.
export interface Artifact {
  kind: string;
  media_type: string;
  data: string;
  prompt?: string;
}

// contracts.MemoryRecall
export interface MemoryRecall {
  memories: {
    id: string;
    scope: string;
    matched?: string[];
    generalized_by?: string;
    title: string;
    description: string;
    condition: string;
    exception?: string;
  }[];
  more?: number;
}

// contracts.ProjectBriefUpdate
export interface BriefUpdate {
  revision: number;
  brief: string;
}

// contracts.LearningJob
export interface LearningJob {
  report: LearningReport;
  similar?: { id: string; title: string; scope: string }[];
  similar_experiences?: { id: string; summary: string }[];
}

// contracts.LearnFromExperienceArgs
export interface LearningReport {
  kind?: string;
  observed?: string;
  context?: string;
  why_it_matters?: string;
  principle_hint?: string;
  applies_to?: string;
}

// contracts.ChatMessage
export interface ChatMessage {
  role: "system" | "user" | "assistant" | "tool";
  // Set on a sidecar's answer: who it is from.
  name?: string;
  client_message_id?: string;
  content?: string;
  images?: ChatImage[];
  artifacts?: Artifact[];
  reasoning_content?: string;
  tool_call_id?: string;
  tool_calls?: ToolCall[];
  status?: ToolStatus;
  eval?: { passed: boolean; output?: string };
  memory_recall?: MemoryRecall;
  project_brief_update?: BriefUpdate;
  learning_job?: LearningJob;
}

// contracts.EventStream
export interface StreamEvent {
  delta_kind?: string;
  client_message_id?: string;
  content?: string | null;
  attachments?: { image_count?: number };
  artifacts?: Artifact[];
  tool_call?: ToolCall | null;
  tool_result?: ToolResult | null;
  hitl_call?: Approval | null;
  hitl_result?: { req_id: string; decision: string } | null;
  compaction?: { summary?: string; err?: string };
  sidecar?: ChildStatus;
  eval?: { passed: boolean; output?: string };
  memory_recall?: MemoryRecall;
  project_brief_update?: BriefUpdate;
  learning_job?: LearningJob;
  elicitation?: Elicitation | null;
  elicitation_result?: { req_id: string; action: string; content?: ElicitValues } | null;
}

// contracts.TokenUsage
export interface TokenUsage {
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
  context_tokens?: number;
  prompt_tokens_details?: { cached_tokens?: number; cache_write_tokens?: number };
  completion_tokens_details?: { reasoning_tokens?: number };
}

// contracts.TaskChecklistItem
export interface Task {
  title: string;
  description: string;
  status: "pending" | "in_progress" | "completed";
}

// contracts.MCPServerStatus
export interface McpStatus {
  server: string;
  reason: string;
}

// contracts.MCPPrompt
export interface McpPrompt {
  server: string;
  name: string;
  description?: string;
  arguments?: { name: string; description?: string; required?: boolean }[];
}

// contracts.MCPResource
export interface McpResource {
  server: string;
  uri: string;
  name: string;
  description?: string;
  mimeType?: string;
  size?: number;
}

// store.SessionMeta
export interface SessionMeta {
  id: string;
  parent_id?: string;
  offsprings?: string[];
  name?: string;
  provider: string;
  model: string;
  cwd?: string;
  project_id?: string;
  created_at?: string;
  updated_at?: string;
  agent_kind?: string;
  eval_bash_script?: string | null;
  max_turns?: number;
  conclusion?: { status: SessionStatus; reason?: string };
  last_turn_meta?: { usage: TokenUsage; context_window: number; provider?: string; model?: string };
}

// glue.SessionOutput
export interface SessionInfo extends SessionMeta {
  context_window?: number;
  thinking?: string;
  available_thinking?: string[] | null;
  input_modalities?: string[] | null;
  tools?: { function?: { name: string; description?: string }; name?: string; description?: string }[];
  skills?: { name: string; description: string }[];
  active_policy?: string;
  available_policies?: string[];
  mcp?: McpStatus[];
}

// glue.SessionView
export interface SessionView {
  meta: SessionMeta;
  history: ChatMessage[] | null;
  status: SessionStatus;
  in_flight: StreamEvent[] | null;
  checklist?: { items: Task[] | null };
  mcp?: McpStatus[];
  prompts?: McpPrompt[];
  resources?: McpResource[];
  pending_approval?: Approval;
  pending_elicitation?: Elicitation;
  active_policy?: string;
  available_policies?: string[];
}

// glue.SessionDetailResponse
export interface SessionDetail {
  meta: SessionMeta;
  records: unknown[] | null;
}

// contracts.SessionSummary
export interface SessionSummary extends SessionMeta {
  updated_at: string;
  active: boolean;
  status?: SessionStatus;
}

// contracts.SessionIdentity
export interface SessionIdentity {
  id: string;
  name?: string;
  agent_kind?: string;
  status: SessionStatus;
}

// glue.TimelineEventResponse
export interface TimelineEvent {
  id: string;
  parent_id: string;
  branch_from?: string;
  kind: string;
  record?: { message?: ChatMessage; compaction?: { summary: string }; text?: string };
  preview?: { role?: string; text?: string; image_count?: number; artifact_count?: number };
}

// glue.TimelineResponse
export interface TimelineView {
  meta?: SessionMeta;
  head: string;
  events: TimelineEvent[];
}

// store.Project
export interface Project {
  id: string;
  name: string;
}

// glue.ListModelOutput
export interface Model {
  model_name: string;
  provider_name: string;
  context_window?: number;
  thinking_levels?: string[] | null;
  input_modalities?: string[] | null;
}

// contracts.ProviderAuthMethod
export interface ProviderAuthMethod {
  method: string;
  name: string;
  description?: string;
  secret_input?: boolean;
}

// glue.LoginProviderOutput and glue.MCPLoginOutput
export interface LoginUpdate {
  status: "pending" | "complete" | "failed";
  error?: string;
  challenge?: { verification_url?: string; user_code?: string };
  url?: string;
  callback?: string;
}

// glue.HITLPoliciesOutput
export interface Policies {
  policies: { name: string; decisions: Record<string, string> }[];
}

// glue.MCPServerView
export interface McpServer {
  name: string;
  transport: string;
  auth: string;
  timeout_seconds?: number;
  url?: string;
  command?: string;
  args?: string[];
  has_token: boolean;
  token_expiry?: string;
}

// glue.MCPServerInput
export interface McpServerInput {
  name: string;
  // contracts.MCPServerConfig
  config: {
    type: string;
    command?: string;
    args?: string[];
    env?: Record<string, string>;
    url?: string;
    headers?: Record<string, string>;
    bearerToken?: string;
    oauth?: Record<string, never>;
    timeoutSeconds?: number;
  };
  clear_env?: boolean;
  clear_headers?: boolean;
}

// glue.MCPProbeOutput
export interface McpProbe {
  server: string;
  tools: number;
  prompts: number;
  resources: number;
  reason?: string;
}

// browser.Status
export interface BrowserStatus {
  clients: { id: string; extension_version: string; connected_at?: string; tabs: number }[] | null;
  sessions:
    | { session_id: string; session_name: string; client: string; tab_id: number; url: string; title: string; last_action: string; last_used: string }[]
    | null;
}
