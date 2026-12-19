package store

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

func ScopeName(projectID uuid.UUID) string {
	if projectID == uuid.Nil {
		return "shared"
	}
	return projectID.String()
}

const (
	MaxMemoryTitle              = 80
	MaxMemoryDescription        = 240
	MaxMemoryCondition          = 240
	MaxMemoryException          = 240
	MinMemoryTriggers           = 3
	MaxMemoryTriggers           = 12
	MaxMemoryTrigger            = 32
	MaxMemoryTags               = 5
	MaxMemoryBody               = 1500
	MaxExperience               = 1000
	MaxExperienceSummary        = 120
	MaxExperienceKeywords       = 8
	MaxExperienceKeyword        = 32
	MaxProjectBriefTLDR         = 150
	MaxProjectBriefDirection    = 150
	MaxProjectBriefCurrentWork  = 200
	MaxProjectBriefDecisions    = 300
	MaxProjectBriefArchitecture = 200
)

const (
	MaxMemoryEvidence    = 5 // evidenced_by links
	MaxMemoryGeneralizes = 2 // generalizes links
)

var tagPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type MemoryMeta struct {
	ID          uuid.UUID `json:"id"`
	ProjectID   uuid.UUID `json:"project_id,omitzero"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Condition   string    `json:"condition"`
	Exception   string    `json:"exception,omitempty"`
	Triggers    []string  `json:"triggers"`
	Tags        []string  `json:"tags,omitempty"`
}

type Memory struct {
	MemoryMeta
	Body string `json:"body,omitempty"`
}

func (m Memory) Validate() error {
	errs := []error{
		checkID("id", m.ID),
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

// ExperienceMeta carries no project on purpose: an experience is evidence of
// one incident, visible to every project, and the scope belongs to the memory
// that cites it. One experience can therefore back rules in several projects.
type ExperienceMeta struct {
	ID       uuid.UUID `json:"id"`
	Summary  string    `json:"summary"`
	Keywords []string  `json:"keywords"`
}

type Experience struct {
	ExperienceMeta
	WhatHappened string `json:"what_happened"`
	WhyItMatters string `json:"why_it_matters"`
}

func (e Experience) Validate() error {
	errs := []error{
		checkID("id", e.ID),
		checkText("summary", e.Summary, MaxExperienceSummary, true),
		checkText("what_happened", e.WhatHappened, MaxExperience, true),
		checkText("why_it_matters", e.WhyItMatters, MaxExperience, true),
	}
	if n := utf8.RuneCountInString(e.WhatHappened) + utf8.RuneCountInString(e.WhyItMatters); n > MaxExperience {
		errs = append(errs, fmt.Errorf("what_happened and why_it_matters: %d chars together, limit %d", n, MaxExperience))
	}
	if n := len(e.Keywords); n == 0 || n > MaxExperienceKeywords {
		errs = append(errs, fmt.Errorf("keywords: need 1–%d, got %d", MaxExperienceKeywords, n))
	}
	for i, k := range e.Keywords {
		errs = append(errs, checkText(fmt.Sprintf("keywords[%d]", i), k, MaxExperienceKeyword, true))
	}
	return errors.Join(errs...)
}

type EdgeType string

const (
	EdgeEvidencedBy EdgeType = "evidenced_by" // memory → experience
	EdgeGeneralizes EdgeType = "generalizes"  // memory → the broader memory
	EdgeBriefSource EdgeType = "brief_source" // project → memory
)

type Edge struct {
	From uuid.UUID `json:"from"`
	To   uuid.UUID `json:"to"`
	Type EdgeType  `json:"type"`
}

// LinkSet is one source's links, keyed by the far end: the target of the
// source's outgoing links, or the source of its incoming ones.
type LinkSet map[uuid.UUID]EdgeType

type ProjectBriefMeta struct {
	ProjectID uuid.UUID `json:"project_id"`
	Revision  int       `json:"revision"`
}

type ProjectBrief struct {
	ProjectBriefMeta
	TLDR         string `json:"tldr,omitempty"`
	Direction    string `json:"direction,omitempty"`
	CurrentWork  string `json:"current_work,omitempty"`
	Decisions    string `json:"decisions,omitempty"`
	Architecture string `json:"architecture,omitempty"`
}

func (b ProjectBrief) Validate() error {
	errs := []error{
		checkText("tldr", b.TLDR, MaxProjectBriefTLDR, false),
		checkText("direction", b.Direction, MaxProjectBriefDirection, false),
		checkText("current_work", b.CurrentWork, MaxProjectBriefCurrentWork, false),
		checkText("decisions", b.Decisions, MaxProjectBriefDecisions, false),
		checkText("architecture", b.Architecture, MaxProjectBriefArchitecture, false),
	}
	return errors.Join(errs...)
}

// Render returns each non-empty section on its own line.
func (b ProjectBrief) Render() string {
	lines := make([]string, 0, 5)
	for _, section := range []struct{ label, text string }{
		{"TLDR", b.TLDR},
		{"Direction", b.Direction},
		{"Current work", b.CurrentWork},
		{"Decisions", b.Decisions},
		{"Architecture", b.Architecture},
	} {
		if text := strings.TrimSpace(section.text); text != "" {
			lines = append(lines, section.label+": "+text)
		}
	}
	return strings.Join(lines, "\n")
}

func checkID(field string, id uuid.UUID) error {
	if id == uuid.Nil {
		return fmt.Errorf("%s: required", field)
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
