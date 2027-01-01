package memory

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

func ExperienceLoopTools() []contracts.Tool {
	return []contracts.Tool{
		{
			Name:        string(contracts.SearchSimilarMemoriesTool),
			Description: "Search memories of every project; some may be unrelated.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "What you are looking for, in your own words.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "Maximum memories to return, 1 to 5; defaults to 5.",
				},
			}, []string{"query"}),
		},
		{
			Name:        string(contracts.SearchSimilarExperiencesTool),
			Description: "Search every experience; some may be unrelated.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "What you are looking for, in your own words.",
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "Maximum experiences to return, 1 to 5; defaults to 5.",
				},
			}, []string{"query"}),
		},
		{
			Name:        string(contracts.GetMemoryTool),
			Description: "Open a memory in full, with its links and evidence.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The memory's id.",
				},
			}, []string{"id"}),
		},
		{
			Name:        string(contracts.InfoExperienceTool),
			Description: "Open an experience in full, with the memories citing it.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The experience's id.",
				},
			}, []string{"id"}),
		},
		{
			Name:        string(contracts.GetProjectBriefTool),
			Description: "Show a project's brief, revision and sources.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"project_id": map[string]any{
					"type":        "string",
					"description": "The project's id; omit for this session's project.",
				},
			}, nil),
		},
		{
			Name:        string(contracts.UpdateProjectBriefTool),
			Description: "Stage a full replacement of a project's brief.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"project_id": map[string]any{
					"type":        "string",
					"description": "The project's id; omit for this session's project.",
				},
				"revision": map[string]any{
					"type":        "integer",
					"description": "The revision get_project_brief showed you.",
				},
				"tldr": map[string]any{
					"type":        "string",
					"description": "What the project is, in one or two sentences. At most 150 characters.",
				},
				"direction": map[string]any{
					"type":        "string",
					"description": "Where it is going now. At most 150 characters.",
				},
				"current_work": map[string]any{
					"type":        "string",
					"description": "Dated lines on what is in flight, newest first. At most 200 characters.",
				},
				"decisions": map[string]any{
					"type":        "string",
					"description": "Settled choices and their reasons. At most 300 characters.",
				},
				"architecture": map[string]any{
					"type":        "string",
					"description": "Components and the path a request takes. At most 200 characters.",
				},
				"sources": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Memory ids the brief rests on; replaces the current list.",
				},
			}, []string{"revision"}),
		},
		{
			Name:        string(contracts.CurrentStagedLearningsTool),
			Description: "Show the staged draft and its open impacts.",
			Parameters:  contracts.ToolParameterObjectSchema(nil, nil),
		},
		{
			Name:        string(contracts.ClearStagedLearningsTool),
			Description: "Discard everything staged and start the draft again; saved memories are untouched.",
			Parameters:  contracts.ToolParameterObjectSchema(nil, nil),
		},
		{
			Name:        string(contracts.AddMemoryTool),
			Description: "Stage a new rule: when X prefer Y unless Z.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"scope": map[string]any{
					"type":        "string",
					"enum":        []string{string(contracts.ScopeProject), string(contracts.ScopeShared)},
					"description": "Where the memory lives: this project, or shared across projects.",
				},
				"title": map[string]any{
					"type":        "string",
					"description": "One line naming the rule.",
				},
				"description": map[string]any{
					"type":        "string",
					"description": "One sentence saying what the rule is.",
				},
				"condition": map[string]any{
					"type":        "string",
					"description": "When the rule applies: the trigger situation.",
				},
				"exception": map[string]any{
					"type":        "string",
					"description": "When the rule does not apply.",
				},
				"triggers": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "3 to 12 words a user would type.",
				},
				"tags": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Up to 5 lowercase-kebab tags, such as go or http-retry.",
				},
				"body": map[string]any{
					"type":        "string",
					"description": "The rule in full: why it holds and how to apply it.",
				},
				"generalizes": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Up to 2 broader memory ids.",
				},
				"experience_id": map[string]any{
					"type":        "string",
					"description": "The experience this rule rests on.",
				},
			}, []string{"scope", "title", "description", "condition", "triggers", "experience_id"}),
		},
		{
			Name:        string(contracts.UpdateMemoryTool),
			Description: "Stage changes to a memory; give only the fields that change.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The memory's id.",
				},
				"title": map[string]any{
					"type":        "string",
					"description": "The new one-line name of the rule.",
				},
				"description": map[string]any{
					"type":        "string",
					"description": "The new one-sentence statement of the rule.",
				},
				"condition": map[string]any{
					"type":        "string",
					"description": "The new trigger situation.",
				},
				"exception": map[string]any{
					"type":        "string",
					"description": "The new exception, or empty to clear it.",
				},
				"triggers": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "3 to 12 words a user would type.",
				},
				"tags": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Up to 5 lowercase-kebab tags.",
				},
				"body": map[string]any{
					"type":        "string",
					"description": "The new text of the rule.",
				},
				"move_to_shared_scope": map[string]any{
					"type":        "boolean",
					"description": "Move to shared scope; cannot be undone.",
				},
				"generalizes": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Up to 2 broader memory ids; replaces the current ones.",
				},
				"add_experience_ids": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Experience ids to add to its evidence.",
				},
				"remove_experience_ids": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Evidence ids to drop; an experience left uncited is deleted.",
				},
			}, []string{"id"}),
		},
		{
			Name:        string(contracts.DeleteMemoryTool),
			Description: "Stage removing a memory.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The memory's id.",
				},
				"reason": map[string]any{
					"type":        "string",
					"description": "Why; shown at approval.",
				},
			}, []string{"id", "reason"}),
		},
		{
			Name:        string(contracts.AddExperienceTool),
			Description: "Stage this job's one experience; memories cite it by its id.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"summary": map[string]any{
					"type":        "string",
					"description": "One line naming what happened.",
				},
				"keywords": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "1 to 8 words the experience should be findable by.",
				},
				"what_happened": map[string]any{
					"type":        "string",
					"description": "What happened, in order.",
				},
				"why_it_matters": map[string]any{
					"type":        "string",
					"description": "What it teaches that the memories rely on.",
				},
			}, []string{"summary", "keywords", "what_happened", "why_it_matters"}),
		},
		{
			Name:        string(contracts.DeleteExperienceTool),
			Description: "Stage removing an experience.",
			Parameters: contracts.ToolParameterObjectSchema(map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "The experience's id.",
				},
				"reason": map[string]any{
					"type":        "string",
					"description": "Why; shown at approval.",
				},
			}, []string{"id", "reason"}),
		},
		{
			Name:        string(contracts.ConcludeLearningsTool),
			Description: "Save the staged draft after approval; ends the job.",
			Parameters:  contracts.ToolParameterObjectSchema(nil, nil),
		},
	}
}

func LearnFromExperienceTool() contracts.Tool {
	return contracts.Tool{
		Name:        string(contracts.LearnFromExperienceTool),
		Description: "Report one lesson that should change how a future session acts. A separate job saves it and sees only this report. Send either new_report or continue_token.",
		Parameters: contracts.ToolParameterObjectSchema(map[string]any{
			"new_report": contracts.ToolParameterObjectSchema(map[string]any{
				"kind": map[string]any{
					"type": "string",
					"enum": []string{
						string(contracts.LearningKindUserCorrection),
						string(contracts.LearningKindSettledDecision),
						string(contracts.LearningKindRootCause),
						string(contracts.LearningKindFailureRecovered),
						string(contracts.LearningKindProjectChange),
						string(contracts.LearningKindUserPreference),
					},
					"description": "What kind of lesson this is.",
				},
				"observed": map[string]any{
					"type":        "string",
					"description": "What happened: the facts and what the user said or did.",
				},
				"context": map[string]any{
					"type":        "string",
					"description": "The task it happened in.",
				},
				"why_it_matters": map[string]any{
					"type":        "string",
					"description": "What a future session should do differently.",
				},
				"principle_hint": map[string]any{
					"type":        "string",
					"description": "When X, prefer Y, unless Z.",
				},
				"applies_to": map[string]any{
					"type": "string",
					"enum": []string{
						string(contracts.LearningAppliesToThisProject),
						string(contracts.LearningAppliesToAnyProject),
						string(contracts.LearningAppliesToUser),
					},
					"description": "Where the lesson holds.",
				},
				"related_memory_ids": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Up to 3 memories this corrects or extends.",
				},
			}, []string{"kind", "observed", "context", "why_it_matters"}),
			"continue_token": map[string]any{
				"type":        "string",
				"description": "Submits the held report unchanged, after you have read the past guidance.",
			},
		}, nil),
	}
}

const maxLearnField = 600

func ParseLearnFromExperienceCall(tc contracts.ToolCall) (contracts.LearnFromExperienceCall, error) {
	call, err := contracts.DecodeToolArguments[contracts.LearnFromExperienceCall](contracts.LearnFromExperienceTool, tc)
	if err != nil {
		return contracts.LearnFromExperienceCall{}, err
	}

	if call.NewReport == nil && call.ContinueToken == "" {
		return contracts.LearnFromExperienceCall{}, errors.New("learn_from_experience: send either new_report or continue_token")
	}
	if call.NewReport != nil && call.ContinueToken != "" {
		return contracts.LearnFromExperienceCall{}, errors.New("learn_from_experience: send new_report or continue_token, not both")
	}

	if call.NewReport != nil {
		report, err := checkLearningReport(*call.NewReport)
		if err != nil {
			return contracts.LearnFromExperienceCall{}, err
		}
		call.NewReport = &report
	}
	return call, nil
}

func ParseLearnFromExperience(tc contracts.ToolCall) (contracts.LearnFromExperienceArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.LearnFromExperienceArgs](contracts.LearnFromExperienceTool, tc)
	if err != nil {
		return contracts.LearnFromExperienceArgs{}, err
	}
	return checkLearningReport(args)
}

func checkLearningReport(args contracts.LearnFromExperienceArgs) (contracts.LearnFromExperienceArgs, error) {
	if !validLearningKind(args.Kind) {
		return contracts.LearnFromExperienceArgs{}, fmt.Errorf("learn_from_experience: kind %q is not one of user_correction, settled_decision, root_cause, failure_recovered, project_change, user_preference", args.Kind)
	}

	if args.AppliesTo != "" && !validLearningAppliesTo(args.AppliesTo) {
		return contracts.LearnFromExperienceArgs{}, fmt.Errorf("learn_from_experience: applies_to %q is not one of this_project, any_project, user", args.AppliesTo)
	}

	args.Observed = strings.TrimSpace(args.Observed)
	args.Context = strings.TrimSpace(args.Context)
	args.WhyItMatters = strings.TrimSpace(args.WhyItMatters)
	args.PrincipleHint = strings.TrimSpace(args.PrincipleHint)

	for _, field := range []struct{ name, text string }{
		{"observed", args.Observed},
		{"context", args.Context},
		{"why_it_matters", args.WhyItMatters},
	} {
		if field.text == "" {
			return contracts.LearnFromExperienceArgs{}, fmt.Errorf("learn_from_experience requires a non-empty %s", field.name)
		}
	}

	for _, field := range []struct{ name, text string }{
		{"observed", args.Observed},
		{"context", args.Context},
		{"why_it_matters", args.WhyItMatters},
		{"principle_hint", args.PrincipleHint},
	} {
		if n := utf8.RuneCountInString(field.text); n > maxLearnField {
			return contracts.LearnFromExperienceArgs{}, fmt.Errorf("learn_from_experience: %s is %d characters; the limit is %d", field.name, n, maxLearnField)
		}
	}

	related, err := checkRelatedMemoryIDs(args.RelatedMemoryIDs)
	if err != nil {
		return contracts.LearnFromExperienceArgs{}, err
	}
	args.RelatedMemoryIDs = related
	return args, nil
}

func validLearningKind(kind contracts.LearningKind) bool {
	switch kind {
	case contracts.LearningKindUserCorrection, contracts.LearningKindSettledDecision,
		contracts.LearningKindRootCause, contracts.LearningKindFailureRecovered,
		contracts.LearningKindProjectChange, contracts.LearningKindUserPreference:
		return true
	}
	return false
}

func validLearningAppliesTo(appliesTo contracts.LearningAppliesTo) bool {
	switch appliesTo {
	case contracts.LearningAppliesToThisProject, contracts.LearningAppliesToAnyProject, contracts.LearningAppliesToUser:
		return true
	}
	return false
}

func checkRelatedMemoryIDs(ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) > 3 {
		return nil, errors.New("learn_from_experience: at most 3 related memories")
	}
	seen := ds.NewSet[uuid.UUID]()
	unique := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			return nil, errors.New("learn_from_experience: a related memory id is empty")
		}
		if seen.Exists(id) {
			continue
		}
		seen.Add(id)
		unique = append(unique, id)
	}
	return unique, nil
}

func ParseSearchMemories(tc contracts.ToolCall) (contracts.SearchMemoriesArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.SearchMemoriesArgs](contracts.SearchSimilarMemoriesTool, tc)
	if err != nil {
		return contracts.SearchMemoriesArgs{}, err
	}
	args.Query = strings.TrimSpace(args.Query)
	if args.Query == "" {
		return contracts.SearchMemoriesArgs{}, errors.New("search_similar_memories requires a query")
	}
	if args.Limit != 0 && (args.Limit < 1 || args.Limit > 5) {
		return contracts.SearchMemoriesArgs{}, errors.New("search_similar_memories: limit must be 1 to 5")
	}
	return args, nil
}

func ParseSearchExperiences(tc contracts.ToolCall) (contracts.SearchExperiencesArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.SearchExperiencesArgs](contracts.SearchSimilarExperiencesTool, tc)
	if err != nil {
		return contracts.SearchExperiencesArgs{}, err
	}
	args.Query = strings.TrimSpace(args.Query)
	if args.Query == "" {
		return contracts.SearchExperiencesArgs{}, errors.New("search_similar_experiences requires a query")
	}
	if args.Limit != 0 && (args.Limit < 1 || args.Limit > 5) {
		return contracts.SearchExperiencesArgs{}, errors.New("search_similar_experiences: limit must be 1 to 5")
	}
	return args, nil
}

func ParseGetMemory(tc contracts.ToolCall) (contracts.IDArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.IDArgs](contracts.GetMemoryTool, tc)
	if err != nil {
		return contracts.IDArgs{}, err
	}
	if args.ID == uuid.Nil {
		return contracts.IDArgs{}, errors.New("get_memory requires an id")
	}
	return args, nil
}

func ParseInfoExperience(tc contracts.ToolCall) (contracts.IDArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.IDArgs](contracts.InfoExperienceTool, tc)
	if err != nil {
		return contracts.IDArgs{}, err
	}
	if args.ID == uuid.Nil {
		return contracts.IDArgs{}, errors.New("info_experience requires an id")
	}
	return args, nil
}

func ParseGetProjectBrief(tc contracts.ToolCall) (contracts.GetProjectBriefArgs, error) {
	return contracts.DecodeToolArguments[contracts.GetProjectBriefArgs](contracts.GetProjectBriefTool, tc)
}

func ParseUpdateProjectBrief(tc contracts.ToolCall) (contracts.ProjectBriefEdit, error) {
	edit, err := contracts.DecodeToolArguments[contracts.ProjectBriefEdit](contracts.UpdateProjectBriefTool, tc)
	if err != nil {
		return contracts.ProjectBriefEdit{}, err
	}
	edit.TLDR = strings.TrimSpace(edit.TLDR)
	edit.Direction = strings.TrimSpace(edit.Direction)
	edit.CurrentWork = strings.TrimSpace(edit.CurrentWork)
	edit.Decisions = strings.TrimSpace(edit.Decisions)
	edit.Architecture = strings.TrimSpace(edit.Architecture)
	if err := checkSources(edit.Sources); err != nil {
		return contracts.ProjectBriefEdit{}, err
	}
	return edit, nil
}

func ParseCurrentStaged(tc contracts.ToolCall) error {
	_, err := contracts.DecodeToolArguments[struct{}](contracts.CurrentStagedLearningsTool, tc)
	return err
}

func ParseClearStaged(tc contracts.ToolCall) error {
	_, err := contracts.DecodeToolArguments[struct{}](contracts.ClearStagedLearningsTool, tc)
	return err
}

func ParseAddMemory(tc contracts.ToolCall) (contracts.AddMemoryArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.AddMemoryArgs](contracts.AddMemoryTool, tc)
	if err != nil {
		return contracts.AddMemoryArgs{}, err
	}
	args.Title = strings.TrimSpace(args.Title)
	args.Description = strings.TrimSpace(args.Description)
	args.Condition = strings.TrimSpace(args.Condition)
	args.Exception = strings.TrimSpace(args.Exception)
	args.Body = strings.TrimSpace(args.Body)
	args.Triggers = trimAll(args.Triggers)
	args.Tags = trimAll(args.Tags)
	if err := checkGeneralizes("add_memory", args.Generalizes); err != nil {
		return contracts.AddMemoryArgs{}, err
	}
	if args.ExperienceID == uuid.Nil {
		return contracts.AddMemoryArgs{}, errors.New("add_memory requires experience_id: stage the experience with add_experience first and pass its id")
	}
	return args, nil
}

func ParseUpdateMemory(tc contracts.ToolCall) (contracts.UpdateMemoryArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.UpdateMemoryArgs](contracts.UpdateMemoryTool, tc)
	if err != nil {
		return contracts.UpdateMemoryArgs{}, err
	}
	if args.ID == uuid.Nil {
		return contracts.UpdateMemoryArgs{}, errors.New("update_memory requires an id")
	}

	trimStringPtr(&args.Title)
	trimStringPtr(&args.Description)
	trimStringPtr(&args.Condition)
	trimStringPtr(&args.Exception)
	trimStringPtr(&args.Body)
	trimSlicePtr(&args.Triggers)
	trimSlicePtr(&args.Tags)

	if args.Generalizes != nil {
		if err := checkGeneralizes("update_memory", *args.Generalizes); err != nil {
			return contracts.UpdateMemoryArgs{}, err
		}
	}

	if args.Title == nil && args.Description == nil && args.Condition == nil && args.Exception == nil &&
		args.Triggers == nil && args.Tags == nil && args.Body == nil && !args.MoveToSharedScope && args.Generalizes == nil && len(args.AddExperienceIDs) == 0 && len(args.RemoveExperienceIDs) == 0 {
		return contracts.UpdateMemoryArgs{}, errors.New("update_memory requires at least one field to change")
	}
	return args, nil
}

func ParseDeleteMemory(tc contracts.ToolCall) (contracts.DeleteMemoryArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.DeleteMemoryArgs](contracts.DeleteMemoryTool, tc)
	if err != nil {
		return contracts.DeleteMemoryArgs{}, err
	}

	if args.ID == uuid.Nil {
		return contracts.DeleteMemoryArgs{}, errors.New("delete_memory requires an id")
	}

	args.Reason = strings.TrimSpace(args.Reason)
	if args.Reason == "" {
		return contracts.DeleteMemoryArgs{}, errors.New("delete_memory requires a reason")
	}
	return args, nil
}

func ParseAddExperience(tc contracts.ToolCall) (contracts.AddExperienceArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.AddExperienceArgs](contracts.AddExperienceTool, tc)
	if err != nil {
		return contracts.AddExperienceArgs{}, err
	}

	args.Summary = strings.TrimSpace(args.Summary)
	args.WhatHappened = strings.TrimSpace(args.WhatHappened)
	args.WhyItMatters = strings.TrimSpace(args.WhyItMatters)
	args.Keywords = trimAll(args.Keywords)
	return args, nil
}

func ParseDeleteExperience(tc contracts.ToolCall) (contracts.DeleteExperienceArgs, error) {
	args, err := contracts.DecodeToolArguments[contracts.DeleteExperienceArgs](contracts.DeleteExperienceTool, tc)
	if err != nil {
		return contracts.DeleteExperienceArgs{}, err
	}

	if args.ID == uuid.Nil {
		return contracts.DeleteExperienceArgs{}, errors.New("delete_experience requires an id")
	}

	args.Reason = strings.TrimSpace(args.Reason)
	if args.Reason == "" {
		return contracts.DeleteExperienceArgs{}, errors.New("delete_experience requires a reason")
	}
	return args, nil
}

func ParseConclude(tc contracts.ToolCall) error {
	_, err := contracts.DecodeToolArguments[struct{}](contracts.ConcludeLearningsTool, tc)
	return err
}

func trimAll(items []string) []string {
	trimmed := make([]string, len(items))
	for i, item := range items {
		trimmed[i] = strings.TrimSpace(item)
	}
	return trimmed
}

func trimStringPtr(value **string) {
	if *value != nil {
		trimmed := strings.TrimSpace(**value)
		*value = &trimmed
	}
}

func trimSlicePtr(value **[]string) {
	if *value != nil {
		trimmed := trimAll(**value)
		*value = &trimmed
	}
}

func checkSources(sources []uuid.UUID) error {
	seen := ds.NewSet[uuid.UUID]()
	for _, id := range sources {
		if id == uuid.Nil {
			return errors.New("update_project_brief: a source id is empty")
		}
		if seen.Exists(id) {
			return errors.New("update_project_brief: the same source twice")
		}
		seen.Add(id)
	}
	return nil
}

func checkGeneralizes(tool string, generalizes []uuid.UUID) error {
	if len(generalizes) > store.MaxMemoryGeneralizes {
		return fmt.Errorf("%s: at most %d generalizes links", tool, store.MaxMemoryGeneralizes)
	}
	seen := ds.NewSet[uuid.UUID]()
	for _, id := range generalizes {
		if id == uuid.Nil {
			return fmt.Errorf("%s: a generalizes id is empty", tool)
		}
		if seen.Exists(id) {
			return fmt.Errorf("%s: the same generalizes id twice", tool)
		}
		seen.Add(id)
	}
	return nil
}
