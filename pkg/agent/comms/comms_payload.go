package comms

import (
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

type DelegationToSidecarLoop struct {
	ParentID uuid.UUID `json:"parent_id"`

	AgentName string `json:"agent_name"`
	Task      string `json:"task"`
	Cwd       string `json:"cwd,omitempty"`

	AcceptanceScript string `json:"acceptance_script,omitempty"`
	MaxTurns         uint64 `json:"max_turns,omitempty"`
}

type DelegationConformation struct {
	Err         string    `json:"error"`
	DelegatedTo uuid.UUID `json:"delegated_to"` // If there is a error we just have it default which is uuid.Nil
}

type DelegatedTaskResponse struct {
	From      uuid.UUID           `json:"from"`
	Name      string              `json:"name,omitempty"`
	AgentKind contracts.AgentKind `json:"agent_kind,omitempty"`

	Status  contracts.SessionStatus `json:"status,omitempty"`
	Summary string                  `json:"summary,omitempty"`
	Error   string                  `json:"error,omitempty"`

	Eval          *contracts.EvalResult         `json:"eval,omitempty"`
	TaskChecklist *contracts.TaskChecklistState `json:"task_checklist,omitempty"`
}

// MemoryRequest is used when in interactive or where read only mode of memory
type MemoryRequest struct {
	Recall  *RecallMemories `json:"recall,omitempty"`
	Inspect *InspectMemory  `json:"inspect,omitempty"`
}

type RecallMemories struct {
	Query       string `json:"query"`
	AllProjects bool   `json:"all_projects,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}

type InspectMemory struct {
	ID uuid.UUID `json:"id"`
}

type MemoryResult struct {
	Output string `json:"output,omitempty"`
	Err    string `json:"error,omitempty"`
}

// LearnFromExperience starts a learning job for one reported experience.
type LearnFromExperience struct {
	ParentID uuid.UUID `json:"parent_id"`
	contracts.LearnFromExperienceArgs
}

type LearnFromExperienceDeclined struct {
	Observed string `json:"observed"`
	Reason   string `json:"reason,omitempty"`
}

type LearningModeQuery struct {
	Observed string `json:"observed"`
}

type LearningModeQueryResp struct {
	Mode         contracts.LearningMode   `json:"mode"`
	PastGuidance []contracts.PastGuidance `json:"past_guidance,omitempty"`
	Err          string                   `json:"error,omitempty"`
}
