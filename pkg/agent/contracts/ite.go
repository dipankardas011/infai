package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// ToolCall is a function-call the model requested. Schema is defined now;
// the tool loop (AccessControl → execution → results) wires it later.
type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

// Function names the tool and carries the JSON-encoded argument object.
type Function struct {
	Name      ToolType `json:"name"`
	Arguments string   `json:"arguments"`
}

func NewToolMessage(callID, content string, status ToolExecutionStatus) ChatMessage {
	return ChatMessage{Role: "tool", ToolCallID: callID, Content: &content, Status: status}
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

func ToolParameterObjectSchema(properties map[string]any, required []string) json.RawMessage {
	if properties == nil {
		properties = map[string]any{}
	}
	schema, err := json.Marshal(struct {
		Type                 string         `json:"type"`
		Properties           map[string]any `json:"properties"`
		Required             []string       `json:"required,omitempty"`
		AdditionalProperties bool           `json:"additionalProperties"`
	}{"object", properties, required, false})
	if err != nil {
		panic(fmt.Sprintf("contracts: tool schema: %v", err))
	}
	return schema
}

type ToolType string

const (
	ReadTool          ToolType = "read"
	WriteTool         ToolType = "write"
	EditTool          ToolType = "edit"
	GlobTool          ToolType = "glob"
	ListTool          ToolType = "list"
	GrepTool          ToolType = "grep"
	BashTool          ToolType = "bash"
	ReadSkillTool     ToolType = "read_skill"
	TaskChecklistTool ToolType = "task_checklist"
	WebFetchTool      ToolType = "webfetch"
	WebSearchTool     ToolType = "websearch"

	LearnFromExperienceTool ToolType = "learn_from_experience"
	RecallMemoriesTool      ToolType = "recall_memories"
	InspectMemoryTool       ToolType = "inspect_memory"

	CurrentStagedLearningsTool   ToolType = "current_staged_learnings"
	ClearStagedLearningsTool     ToolType = "clear_staged_learnings"
	AddMemoryTool                ToolType = "add_memory"
	UpdateMemoryTool             ToolType = "update_memory"
	DeleteMemoryTool             ToolType = "delete_memory"
	GetMemoryTool                ToolType = "get_memory"
	AddExperienceTool            ToolType = "add_experience"
	DeleteExperienceTool         ToolType = "delete_experience" // explicit control for LLM and yes the orphan rule only fires when nothing cites it any more
	InfoExperienceTool           ToolType = "info_experience"
	GetProjectBriefTool          ToolType = "get_project_brief"
	UpdateProjectBriefTool       ToolType = "update_project_brief"
	ConcludeLearningsTool        ToolType = "conclude_learnings"
	SearchSimilarExperiencesTool ToolType = "search_similar_experiences"
	SearchSimilarMemoriesTool    ToolType = "search_similar_memories"

	GitStatusTool ToolType = "git_status"

	BrowserClientsTool  ToolType = "browser_clients"
	BrowserNavigateTool ToolType = "browser_navigate"
	BrowserReadTool     ToolType = "browser_read"
	BrowserActTool      ToolType = "browser_act"
	BrowserScrollTool   ToolType = "browser_scroll"

	DelegateSidecarLoopTool           ToolType = "delegate_sidecar_loop"
	DelegateBackgroundSidecarLoopTool ToolType = "delegate_background_sidecar_loop"
)

// MCPToolPrefix marks a tool name that came from an MCP server, so every
// consumer identifies such a tool from its name alone. § actuators.mcpToolName
const MCPToolPrefix = "mcp_"

// MCPToolWildcard is the policy key that covers every MCP tool. The HITL
// policy checks it when an exact tool name is absent and the tool carries the
// MCP prefix.
const MCPToolWildcard ToolType = "mcp_*"

func IsMCPTool(name string) bool {
	return strings.HasPrefix(name, MCPToolPrefix)
}

func IsToolTypeSkill(t ToolType) bool {
	switch t {
	case ReadSkillTool:
		return true
	default:
		return false
	}
}

type ToolExecutionStatus string

const (
	ToolExecutionSuccess ToolExecutionStatus = "success"
	ToolExecutionDenied  ToolExecutionStatus = "denied"
	ToolExecutionPending ToolExecutionStatus = "pending"
	ToolExecutionError   ToolExecutionStatus = "error"
)

type ToolExecutionResult struct {
	Status   ToolExecutionStatus
	CallID   string
	CallName ToolType
	Output   string
	Error    string
}

// FailureResponsibility names who owns a tool failure: the model that asked for
// it, the session that dispatched it, the environment the tool touched, or the
// tool itself.
type FailureResponsibility string

const (
	ResponsibilityAgent       FailureResponsibility = "agent"
	ResponsibilitySession     FailureResponsibility = "session"
	ResponsibilityEnvironment FailureResponsibility = "environment"
	ResponsibilityTool        FailureResponsibility = "tool"
	ResponsibilityUser        FailureResponsibility = "user"
)

// ExecutionError is the failure shape every tool executor returns. Error is safe
// to send back to the model; the underlying cause is retained for logs only.
type ExecutionError struct {
	Tool           ToolType
	Code           string
	Reason         string
	Responsibility FailureResponsibility
	cause          error
}

// NewToolExecutionError is a tool failure the model is allowed to read.
func NewToolExecutionError(tool ToolType, code, reason string, responsibility FailureResponsibility, cause error) error {
	return &ExecutionError{
		Tool:           tool,
		Code:           code,
		Reason:         reason,
		Responsibility: responsibility,
		cause:          cause,
	}
}

func (e *ExecutionError) Error() string {
	return fmt.Sprintf("tool %q failed (%s): %s; responsibility: %s", e.Tool, e.Code, e.Reason, e.Responsibility)
}

func (e *ExecutionError) Unwrap() error { return e.cause }

// DecodeToolArguments enforces the argument contract shared by every tool: one
// JSON object, no unknown fields, no trailing values.
func DecodeToolArguments[T any](tool ToolType, tc ToolCall) (T, error) {
	var args T

	raw := strings.TrimSpace(tc.Function.Arguments)
	if raw == "" || raw[0] != '{' {
		return args, NewToolExecutionError(tool, "invalid_arguments", "tool arguments must be a JSON object", ResponsibilityAgent, nil)
	}

	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		reason := "tool arguments do not match the tool schema: " + toolArgumentMismatch(err)
		return args, NewToolExecutionError(tool, "invalid_arguments", reason, ResponsibilityAgent, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return args, NewToolExecutionError(tool, "invalid_arguments", "tool arguments must contain one JSON value", ResponsibilityAgent, nil)
		}
		return args, NewToolExecutionError(tool, "invalid_arguments", "tool arguments contain trailing invalid JSON", ResponsibilityAgent, err)
	}
	return args, nil
}

// toolArgumentMismatch turns a decoder error into a sentence a model can act
// on. A type error names the JSON field and both types; anything else (an
// unknown field, malformed JSON) already has a usable message.
func toolArgumentMismatch(err error) string {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Field != "" {
		return fmt.Sprintf("field %q must be %s, got %s", typeErr.Field, typeErr.Type, typeErr.Value)
	}
	return err.Error()
}

// RunBounded releases the caller when a tool exceeds its deadline. Tool work
// cannot be interrupted once started — neither a syscall nor a locked in-memory
// mutation — so the worker finishes and discards its result. Only this tool's
// own deadline is reported as a timeout; an outer cancellation is passed through.
func RunBounded(sessionCtx context.Context, tool ToolType, timeout time.Duration, run func() (string, error)) (string, error) {
	timeoutCause := fmt.Errorf("%s exceeded the %s execution limit", tool, timeout)
	ctx, cancel := context.WithTimeoutCause(sessionCtx, timeout, timeoutCause)
	defer cancel()

	results := make(chan toolResult, 1)
	go func() {
		output, err := run()
		results <- toolResult{output: output, err: err}
	}()

	select {
	case <-ctx.Done():
		if cause := context.Cause(ctx); errors.Is(cause, timeoutCause) {
			return "", NewToolExecutionError(tool, "execution_timeout", fmt.Sprintf("the tool did not finish within %s", timeout), ResponsibilityTool, cause)
		}
		return "", ctx.Err()
	case result := <-results:
		return result.output, result.err
	}
}

type toolResult struct {
	output string
	err    error
}
