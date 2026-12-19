package contracts

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

type EventStreamKind string

const (
	// DeltaContent is the model's visible answer text.
	DeltaContent EventStreamKind = "content"
	// DeltaReasoning is the model's reasoning text (shown separately).
	DeltaReasoning EventStreamKind = "reasoning"

	// EventProviderEvent is the model provider speaking for itself: a retry
	// notice, a failed request, an endpoint-level message.
	EventProviderEvent EventStreamKind = "provider_event"

	// NotifyAgentUsage reports token usage for the last model request.
	NotifyAgentUsage EventStreamKind = "agent_usage"

	// Session-owned runtime notifications exposed to observers.
	EventSessionFatal  EventStreamKind = "session_fatal"
	EventSubscriberGap EventStreamKind = "subscriber_gap"

	// EventSessionTransitionState carries the session status in Content.
	// It is the only kind that moves the status, whether the transition comes
	// from the agent's own loop or from a session operation.
	EventSessionTransitionState EventStreamKind = "session_transition_state"

	/// ToolCall
	EventToolCall   EventStreamKind = "tool_call"
	EventToolResult EventStreamKind = "tool_result"

	// EventChildStatus is a child agent (sidecar_loop, experience_loop) reporting its status.
	// It reaches a client watching the caller, so a delegated session is
	// visible without the client joining it.
	EventChildStatus EventStreamKind = "child_status"

	// EventArtifact reports a non-text payload the model produced, such as a
	// generated image. Attachments carries the count; the bytes stay in the
	// record's blob.
	EventArtifact EventStreamKind = "artifact"

	/// TaskChecklist
	EventToolTaskCheckList EventStreamKind = "task_checklist_result"
	// SkillLoaded
	EventSkillLoad EventStreamKind = "skill_load"

	// EventEvalResult reports the outcome of a sidecar's acceptance script for
	// the answer it just graded.
	EventEvalResult EventStreamKind = "eval_result"

	/// User Prompt
	EventMessageFromAgentInbox EventStreamKind = "message_from_agent_inbox"

	/// CompactionTriggered
	EventManualCompactionTriggered EventStreamKind = "session_manual_compaction"
	EventAutoCompactionTriggered   EventStreamKind = "session_auto_compaction"

	/// HITL
	EventApprovalRequested EventStreamKind = "approval_requested"
	EventApprovalResolved  EventStreamKind = "approval_resolved"

	// EventHITLPolicyChanged
	EventHITLPolicyChanged EventStreamKind = "hitl_policy_changed"

	/// MCP Elicitation
	EventElicitationRequested EventStreamKind = "elicitation_requested"
	EventElicitationResolved  EventStreamKind = "elicitation_resolved"

	/// Compaction Result
	EventCompactionExecuted EventStreamKind = "compaction_executed"
)

type EventStream struct {
	Kind      EventStreamKind `json:"delta_kind,omitempty"`
	Timestamp time.Time       `json:"ts"`

	ClientMessageID string `json:"client_message_id,omitempty"`

	Content     *string           `json:"content"`
	Attachments *EventAttachments `json:"attachments,omitempty"`
	// Artifacts carries the non-text payload the model produced in this turn.
	Artifacts []Artifact `json:"artifacts,omitempty"`

	ToolCall   *ToolCall            `json:"tool_call"`
	ToolResult *ToolExecutionResult `json:"tool_result"`

	HITLCall   *ApprovalRequest    `json:"hitl_call"`
	HITLResult *ApprovalConclusion `json:"hitl_result"`

	Compaction *CompactionResult `json:"compaction,omitempty"`

	Child *ChildStatus `json:"sidecar,omitempty"`

	Eval *EvalResult `json:"eval,omitempty"`

	MemoryRecall       *MemoryRecall       `json:"memory_recall,omitempty"`
	ProjectBriefUpdate *ProjectBriefUpdate `json:"project_brief_update,omitempty"`
	LearningJob        *LearningJob        `json:"learning_job,omitempty"`

	Elicitation       *ElicitationRequest    `json:"elicitation"`
	ElicitationResult *ElicitationConclusion `json:"elicitation_result"`
}

type ChildStatus struct {
	ID        uuid.UUID     `json:"id"`
	Name      string        `json:"name,omitempty"`
	AgentKind AgentKind     `json:"agent_kind,omitempty"`
	Status    SessionStatus `json:"status,omitempty"`
}

type CompactionResult struct {
	Summary   string `json:"summary,omitempty"`
	Err       string `json:"err,omitempty"`
	Automatic bool   `json:"automatic,omitempty"`
}

type EventAttachments struct {
	ImageCount int `json:"image_count,omitempty"`
}

func ToolCallDisplay(call ToolCall) string {
	if call.Function.Arguments == "" {
		return string(call.Function.Name)
	}
	return fmt.Sprintf("%s %s", call.Function.Name, call.Function.Arguments)
}
