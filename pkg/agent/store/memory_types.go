package store

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Scope is "shared" or "proj_<uuid>", also the folder name under mappings/.
type Scope string

const SharedScope Scope = "shared"

const projectScopePrefix = "proj_"

func ProjectScope(id uuid.UUID) Scope {
	return Scope(projectScopePrefix + id.String())
}

func (s Scope) ProjectID() (uuid.UUID, bool) {
	rest, ok := strings.CutPrefix(string(s), projectScopePrefix)
	if !ok {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(rest)
	if err != nil || id == uuid.Nil || ProjectScope(id) != s {
		return uuid.Nil, false
	}
	return id, true
}

func (s Scope) Valid() bool {
	if s == SharedScope {
		return true
	}
	_, ok := s.ProjectID()
	return ok
}

// Field limits, in characters (runes). §.agents/design/memory.md 2.1–2.3
const (
	MaxMemoryTitle       = 80
	MaxMemoryDescription = 240
	MaxMemoryCondition   = 240
	MaxMemoryException   = 240
	MinMemoryTriggers    = 3
	MaxMemoryTriggers    = 12
	MaxMemoryTrigger     = 32
	MaxMemoryTags        = 5
	MaxMemoryBody        = 1500
	MaxExperience        = 3000 // what_happened + why_it_matters together
	MaxBrief             = 3000
)

var tagPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type Memory struct {
	ID          uuid.UUID `yaml:"id"`
	Scope       Scope     `yaml:"scope"`
	Title       string    `yaml:"title"`
	Description string    `yaml:"description"`
	Condition   string    `yaml:"condition"`
	Exception   string    `yaml:"exception,omitempty"`
	Triggers    []string  `yaml:"triggers,flow"`
	Tags        []string  `yaml:"tags,omitempty,flow"`
	Body        string    `yaml:"-"`
}

func (m Memory) Validate() error {
	errs := []error{
		checkID("id", m.ID),
		checkScope(m.Scope),
		checkText("title", m.Title, MaxMemoryTitle, true),
		checkText("description", m.Description, MaxMemoryDescription, true),
		checkText("condition", m.Condition, MaxMemoryCondition, true),
		checkText("exception", m.Exception, MaxMemoryException, false),
		checkText("body", m.Body, MaxMemoryBody, false),
	}
	if n := len(m.Triggers); n < MinMemoryTriggers || n > MaxMemoryTriggers {
		errs = append(errs, fmt.Errorf("triggers: need %d–%d, got %d", MinMemoryTriggers, MaxMemoryTriggers, n))
	}
	for i, t := range m.Triggers {
		errs = append(errs, checkText(fmt.Sprintf("triggers[%d]", i), t, MaxMemoryTrigger, true))
	}
	if len(m.Tags) > MaxMemoryTags {
		errs = append(errs, fmt.Errorf("tags: at most %d, got %d", MaxMemoryTags, len(m.Tags)))
	}
	for i, t := range m.Tags {
		if !tagPattern.MatchString(t) {
			errs = append(errs, fmt.Errorf("tags[%d]: %q is not lowercase-kebab", i, t))
		}
	}
	return errors.Join(errs...)
}

type Experience struct {
	ID           uuid.UUID `yaml:"id"`
	Scope        Scope     `yaml:"scope"`
	SessionID    uuid.UUID `yaml:"session_id"`
	WhatHappened string    `yaml:"what_happened"`
	WhyItMatters string    `yaml:"why_it_matters"`
}

func (e Experience) Validate() error {
	errs := []error{
		checkID("id", e.ID),
		checkScope(e.Scope),
		checkID("session_id", e.SessionID),
		checkText("what_happened", e.WhatHappened, MaxExperience, true),
		checkText("why_it_matters", e.WhyItMatters, MaxExperience, true),
	}
	if n := utf8.RuneCountInString(e.WhatHappened) + utf8.RuneCountInString(e.WhyItMatters); n > MaxExperience {
		errs = append(errs, fmt.Errorf("what_happened + why_it_matters: %d chars, limit %d", n, MaxExperience))
	}
	return errors.Join(errs...)
}

type EdgeType string

const (
	EdgeEvidencedBy EdgeType = "evidenced_by" // memory → experience
	EdgeGeneralizes EdgeType = "generalizes"  // memory → the broader memory
	EdgeRelated     EdgeType = "related"      // memory → memory
	EdgeBriefSource EdgeType = "brief_source" // project → memory
)

// Edge is stored in the edges.jsonl of its From object's scope.
type Edge struct {
	From        uuid.UUID `json:"from"`
	To          uuid.UUID `json:"to"`
	Type        EdgeType  `json:"type"`
	NeedsReview bool      `json:"needs_review,omitempty"`
}

type Project struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type Brief struct {
	Revision int    `yaml:"revision"`
	Text     string `yaml:"-"`
}

type UsageEventKind string

const (
	UsageInjected  UsageEventKind = "injected"
	UsageInspected UsageEventKind = "inspected"
	UsageCorrected UsageEventKind = "corrected"
)

type UsageEvent struct {
	Ts        time.Time      `json:"ts"`
	MemoryID  uuid.UUID      `json:"memory_id"`
	SessionID uuid.UUID      `json:"session_id"`
	Event     UsageEventKind `json:"event"`
}

type LearningDecision string

const (
	DecisionLearn     LearningDecision = "learn"
	DecisionGuidance  LearningDecision = "guidance"
	DecisionUndo      LearningDecision = "undo" // phase 2 digest undo
	DecisionDiscarded LearningDecision = "discarded"
)

// LearningEntry.ExperienceID is nil when the job failed or was discarded.
type LearningEntry struct {
	Ts                 time.Time        `json:"ts"`
	ExperienceID       *uuid.UUID       `json:"experience_id"`
	CreatedIDs         []uuid.UUID      `json:"created_ids,omitempty"`
	RefinedIDs         []uuid.UUID      `json:"refined_ids,omitempty"`
	ReinforcedIDs      []uuid.UUID      `json:"reinforced_ids,omitempty"`
	RetiredIDs         []uuid.UUID      `json:"retired_ids,omitempty"`
	InspectedMemoryIDs []uuid.UUID      `json:"inspected_memory_ids,omitempty"`
	BriefUpdated       bool             `json:"brief_updated"`
	Decision           LearningDecision `json:"decision"`
	GuidanceText       string           `json:"guidance_text,omitempty"`
	DiscardReason      string           `json:"discard_reason,omitempty"`
	Explanation        string           `json:"explanation,omitempty"`
	Revisions          int              `json:"revisions"`
}

func checkID(field string, id uuid.UUID) error {
	if id == uuid.Nil {
		return fmt.Errorf("%s: required", field)
	}
	return nil
}

func checkScope(s Scope) error {
	if !s.Valid() {
		return fmt.Errorf("scope: %q is not shared or proj_<uuid>", s)
	}
	return nil
}

func checkText(field, v string, limit int, required bool) error {
	if required && strings.TrimSpace(v) == "" {
		return fmt.Errorf("%s: required", field)
	}
	if n := utf8.RuneCountInString(v); n > limit {
		return fmt.Errorf("%s: %d chars, limit %d", field, n, limit)
	}
	return nil
}
