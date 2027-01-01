package contracts

import (
	"github.com/google/uuid"
)

type Scope string

const (
	ScopeProject Scope = "project"
	ScopeShared  Scope = "shared"
)

type ImpactKind string

const (
	ImpactMemory       ImpactKind = "memory"
	ImpactExperience   ImpactKind = "experience"
	ImpactProjectBrief ImpactKind = "project_brief"
)

type SearchMemoriesArgs struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type SearchExperiencesArgs struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type IDArgs struct {
	ID uuid.UUID `json:"id"`
}

type GetProjectBriefArgs struct {
	ProjectID uuid.UUID `json:"project_id,omitempty"`
}

type AddMemoryArgs struct {
	Scope        Scope       `json:"scope"`
	Title        string      `json:"title"`
	Description  string      `json:"description"`
	Condition    string      `json:"condition"`
	Exception    string      `json:"exception,omitempty"`
	Triggers     []string    `json:"triggers"`
	Tags         []string    `json:"tags,omitempty"`
	Body         string      `json:"body,omitempty"`
	Generalizes  []uuid.UUID `json:"generalizes,omitempty"`
	ExperienceID uuid.UUID   `json:"experience_id"`
}

type UpdateMemoryArgs struct {
	ID                  uuid.UUID    `json:"id"`
	Title               *string      `json:"title,omitempty"`
	Description         *string      `json:"description,omitempty"`
	Condition           *string      `json:"condition,omitempty"`
	Exception           *string      `json:"exception,omitempty"`
	Triggers            *[]string    `json:"triggers,omitempty"`
	Tags                *[]string    `json:"tags,omitempty"`
	Body                *string      `json:"body,omitempty"`
	MoveToSharedScope   bool         `json:"move_to_shared_scope,omitempty"`
	Generalizes         *[]uuid.UUID `json:"generalizes,omitempty"`
	AddExperienceIDs    []uuid.UUID  `json:"add_experience_ids,omitempty"`
	RemoveExperienceIDs []uuid.UUID  `json:"remove_experience_ids,omitempty"`
}

type DeleteMemoryArgs struct {
	ID     uuid.UUID `json:"id"`
	Reason string    `json:"reason"`
}

type AddExperienceArgs struct {
	Summary      string   `json:"summary"`
	Keywords     []string `json:"keywords"`
	WhatHappened string   `json:"what_happened"`
	WhyItMatters string   `json:"why_it_matters"`
}

type LearnFromExperienceArgs struct {
	Kind             LearningKind      `json:"kind"`
	Observed         string            `json:"observed"`
	Context          string            `json:"context"`
	WhyItMatters     string            `json:"why_it_matters"`
	PrincipleHint    string            `json:"principle_hint,omitempty"`
	AppliesTo        LearningAppliesTo `json:"applies_to,omitempty"`
	RelatedMemoryIDs []uuid.UUID       `json:"related_memory_ids,omitempty"`
	Mode             LearningMode      `json:"mode,omitempty"` // Written by the harness, never by the model
}

type LearnFromExperienceCall struct {
	NewReport     *LearnFromExperienceArgs `json:"new_report,omitempty"`
	ContinueToken string                   `json:"continue_token,omitempty"`
}

type PastGuidance struct {
	Observed string `json:"observed"` // Observed by Agent
	Reason   string `json:"reason"`   // Feedback by the user
}

type LearningKind string

const (
	LearningKindUserCorrection   LearningKind = "user_correction"
	LearningKindSettledDecision  LearningKind = "settled_decision"
	LearningKindRootCause        LearningKind = "root_cause"
	LearningKindFailureRecovered LearningKind = "failure_recovered"
	LearningKindProjectChange    LearningKind = "project_change"
	LearningKindUserPreference   LearningKind = "user_preference"
)

type LearningMode string

const (
	GuidedLearning LearningMode = "guided_learning"
	SelfLearning   LearningMode = "self_learning"
)

type LearningAppliesTo string

const (
	LearningAppliesToThisProject LearningAppliesTo = "this_project"
	LearningAppliesToAnyProject  LearningAppliesTo = "any_project"
	LearningAppliesToUser        LearningAppliesTo = "user"
)

type DeleteExperienceArgs struct {
	ID     uuid.UUID `json:"id"`
	Reason string    `json:"reason"`
}

type Impact struct {
	Kind ImpactKind `json:"kind"`
	ID   uuid.UUID  `json:"id"`
	Why  string     `json:"why"`
}

type MemoryRef struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

type MemoryLink struct {
	Kind  string    `json:"kind"`
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

type MemoryView struct {
	ID          uuid.UUID    `json:"id"`
	Scope       string       `json:"scope"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Condition   string       `json:"condition"`
	Exception   string       `json:"exception,omitempty"`
	Triggers    []string     `json:"triggers"`
	Tags        []string     `json:"tags,omitempty"`
	Body        string       `json:"body,omitempty"`
	Links       []MemoryLink `json:"links,omitempty"`
	Evidence    []uuid.UUID  `json:"evidence,omitempty"`
	InBrief     bool         `json:"in_brief,omitempty"`
}

type ExperienceView struct {
	ID       uuid.UUID   `json:"id"`
	Summary  string      `json:"summary"`
	Keywords []string    `json:"keywords"`
	Body     string      `json:"body,omitempty"`
	CitedBy  []MemoryRef `json:"cited_by,omitempty"`
}

type MemoryResponse struct {
	Memory  *MemoryView `json:"memory,omitempty"`
	Impacts []Impact    `json:"impacts,omitempty"`
}

type ExperienceResponse struct {
	Experience *ExperienceView `json:"experience,omitempty"`
	Impacts    []Impact        `json:"impacts,omitempty"`
}

type MemoryHit struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Scope       string    `json:"scope"`
	Description string    `json:"description,omitempty"`
	Condition   string    `json:"condition,omitempty"`
	Exception   string    `json:"exception,omitempty"`
	Matched     []string  `json:"matched,omitempty"`
}

type ExperienceHit struct {
	ID      uuid.UUID `json:"id"`
	Summary string    `json:"summary"`
	Matched []string  `json:"matched,omitempty"`
}

type SearchMemoriesResponse struct {
	Hits []MemoryHit `json:"hits"`
	More int         `json:"more,omitempty"`
}

type SearchExperiencesResponse struct {
	Hits []ExperienceHit `json:"hits"`
	More int             `json:"more,omitempty"`
}

type ProjectBriefResponse struct {
	ProjectID    uuid.UUID   `json:"project_id"`
	Revision     int         `json:"revision"`
	TLDR         string      `json:"tldr"`
	Direction    string      `json:"direction"`
	CurrentWork  string      `json:"current_work"`
	Decisions    string      `json:"decisions"`
	Architecture string      `json:"architecture"`
	Sources      []uuid.UUID `json:"sources,omitempty"`
	Impacts      []Impact    `json:"impacts,omitempty"`
}

type StagedResponse struct {
	Experience           *ExperienceView     `json:"experience,omitempty"`
	AddedMemories        []MemoryView        `json:"added_memories,omitempty"`
	UpdatedMemories      []MemoryView        `json:"updated_memories,omitempty"`
	DeletedMemories      []DeletedMemory     `json:"deleted_memories,omitempty"`
	DeletedExperiences   []DeletedExperience `json:"deleted_experiences,omitempty"`
	UpdatedProjectBriefs []ProjectBriefEdit  `json:"updated_project_briefs,omitempty"`
	Impacts              []Impact            `json:"impacts,omitempty"`
}

type ConclusionResponse struct {
	Outcome string `json:"outcome"`
}

type DeletedMemory struct {
	ID     uuid.UUID `json:"id"`
	Reason string    `json:"reason"`
}

type DeletedExperience struct {
	ID     uuid.UUID `json:"id"`
	Reason string    `json:"reason"`
}

type ProjectBriefEdit struct {
	ProjectID    uuid.UUID   `json:"project_id"`
	Revision     int         `json:"revision"`
	TLDR         string      `json:"tldr"`
	Direction    string      `json:"direction"`
	CurrentWork  string      `json:"current_work"`
	Decisions    string      `json:"decisions"`
	Architecture string      `json:"architecture"`
	Sources      []uuid.UUID `json:"sources,omitempty"`
}
