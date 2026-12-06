package memory

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

const maxLearnField = 600

func RecallMemoriesTool() contracts.Tool {
	return contracts.Tool{
		Name:        string(contracts.RecallMemoriesTool),
		Description: "Search long-term memory beyond the memories recalled for this message. Returns each memory's id, scope, title, description and condition, and why it matched. Open one with inspect_memory.",
		Parameters: contracts.ToolParameterObjectSchema(map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "What you are looking for, in your own words. Rewrite the memory's likely wording into it if the first search misses.",
			},
			"all_projects": map[string]any{
				"type":        "boolean",
				"description": "Search every project, not only this one and shared memory. Other projects' memories rank lower and are labelled other-project.",
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "Maximum memories to return, at most 5; defaults to 5.",
			},
		}, []string{"query"}),
	}
}

func InspectMemoryTool() contracts.Tool {
	return contracts.Tool{
		Name:        string(contracts.InspectMemoryTool),
		Description: "Open one memory in full by id: its body, triggers, tags and the memories it links to. Ids come from a memory_recall block or recall_memories.",
		Parameters: contracts.ToolParameterObjectSchema(map[string]any{
			"id": map[string]any{
				"type":        "string",
				"description": "The memory's id, as shown in memory_recall or recall_memories.",
			},
		}, []string{"id"}),
	}
}

func LearnFromExperienceTool() contracts.Tool {
	return contracts.Tool{
		Name:        string(contracts.LearnFromExperienceTool),
		Description: "Record something this session learned so a future session acts differently. Runs a separate learning agent on your report alone; it sees nothing else from this conversation.",
		Parameters: contracts.ToolParameterObjectSchema(map[string]any{
			"observed": map[string]any{
				"type":        "string",
				"description": "What concretely happened: the facts, and what the user said or did.",
			},
			"context": map[string]any{
				"type":        "string",
				"description": "The task or situation it happened in.",
			},
			"why_it_matters": map[string]any{
				"type":        "string",
				"description": "Why a future session would act differently knowing this.",
			},
			"principle_hint": map[string]any{
				"type":        "string",
				"description": "Optional draft principle: when X, prefer Y, unless Z.",
			},
		}, []string{"observed", "context", "why_it_matters"}),
	}
}

type recallArguments struct {
	Query       string `json:"query"`
	AllProjects bool   `json:"all_projects"`
	Limit       int    `json:"limit"`
}

type inspectArguments struct {
	ID string `json:"id"`
}

type learnArguments struct {
	Observed      string `json:"observed"`
	Context       string `json:"context"`
	WhyItMatters  string `json:"why_it_matters"`
	PrincipleHint string `json:"principle_hint"`
}

// ParseMemoryRequest validates a memory tool call and turns it into the request
// the engine serves.
func ParseMemoryRequest(tc contracts.ToolCall) (comms.MemoryRequest, error) {
	switch contracts.ToolType(tc.Function.Name) {
	case contracts.RecallMemoriesTool:
		args, err := contracts.DecodeToolArguments[recallArguments](contracts.RecallMemoriesTool, tc)
		if err != nil {
			return comms.MemoryRequest{}, err
		}
		query := strings.TrimSpace(args.Query)
		if query == "" {
			return comms.MemoryRequest{}, errors.New("recall_memories requires a non-empty query")
		}
		return comms.MemoryRequest{Recall: &comms.RecallMemories{
			Query:       query,
			AllProjects: args.AllProjects,
			Limit:       args.Limit,
		}}, nil

	case contracts.InspectMemoryTool:
		args, err := contracts.DecodeToolArguments[inspectArguments](contracts.InspectMemoryTool, tc)
		if err != nil {
			return comms.MemoryRequest{}, err
		}
		id, err := uuid.Parse(strings.TrimSpace(args.ID))
		if err != nil {
			return comms.MemoryRequest{}, fmt.Errorf("inspect_memory: %q is not a memory id", args.ID)
		}
		return comms.MemoryRequest{Inspect: &comms.InspectMemory{ID: id}}, nil

	case contracts.LearnFromExperienceTool:
		args, err := contracts.DecodeToolArguments[learnArguments](contracts.LearnFromExperienceTool, tc)
		if err != nil {
			return comms.MemoryRequest{}, err
		}
		report := comms.LearnFromExperience{
			Observed:      strings.TrimSpace(args.Observed),
			Context:       strings.TrimSpace(args.Context),
			WhyItMatters:  strings.TrimSpace(args.WhyItMatters),
			PrincipleHint: strings.TrimSpace(args.PrincipleHint),
		}
		for _, field := range []struct{ name, text string }{
			{"observed", report.Observed},
			{"context", report.Context},
			{"why_it_matters", report.WhyItMatters},
		} {
			if field.text == "" {
				return comms.MemoryRequest{}, fmt.Errorf("learn_from_experience requires a non-empty %s", field.name)
			}
		}
		for _, field := range []struct{ name, text string }{
			{"observed", report.Observed},
			{"context", report.Context},
			{"why_it_matters", report.WhyItMatters},
			{"principle_hint", report.PrincipleHint},
		} {
			if n := utf8.RuneCountInString(field.text); n > maxLearnField {
				return comms.MemoryRequest{}, fmt.Errorf("learn_from_experience: %s is %d characters; the limit is %d", field.name, n, maxLearnField)
			}
		}
		return comms.MemoryRequest{Learn: &report}, nil

	}
	return comms.MemoryRequest{}, fmt.Errorf("%s is not a memory tool", tc.Function.Name)
}
