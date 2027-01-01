package tui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

func isMemoryTool(name string) bool {
	switch contracts.ToolType(name) {
	case contracts.LearnFromExperienceTool, contracts.RecallMemoriesTool, contracts.InspectMemoryTool,
		contracts.CurrentStagedLearningsTool, contracts.ClearStagedLearningsTool, contracts.AddMemoryTool, contracts.UpdateMemoryTool,
		contracts.DeleteMemoryTool, contracts.GetMemoryTool, contracts.AddExperienceTool,
		contracts.DeleteExperienceTool, contracts.InfoExperienceTool, contracts.GetProjectBriefTool,
		contracts.UpdateProjectBriefTool, contracts.ConcludeLearningsTool,
		contracts.SearchSimilarExperiencesTool, contracts.SearchSimilarMemoriesTool:
		return true
	}
	return false
}

func decodeToolArguments[T any](arguments string) (T, bool) {
	var args T
	err := json.Unmarshal([]byte(arguments), &args)
	return args, err == nil
}

// memoryToolPreview is the readable body of a memory or learning tool call; ok
// is false when the arguments do not decode.
func memoryToolPreview(name, arguments string) (preview string, ok bool) {
	switch contracts.ToolType(name) {
	case contracts.LearnFromExperienceTool:
		call, ok := decodeToolArguments[contracts.LearnFromExperienceCall](arguments)
		if !ok {
			return "", false
		}

		var args contracts.LearnFromExperienceArgs
		switch {
		case call.NewReport != nil:
			args = *call.NewReport
		case call.ContinueToken != "":
			return "continue_token  " + call.ContinueToken, true
		default: // chats saved before new_report
			if args, ok = decodeToolArguments[contracts.LearnFromExperienceArgs](arguments); !ok {
				return "", false
			}
		}

		head := string(args.Kind)
		if args.AppliesTo != "" {
			head += " · " + string(args.AppliesTo)
		}
		lines := []string{head, "observed  " + args.Observed, "why  " + args.WhyItMatters}
		if args.PrincipleHint != "" {
			lines = append(lines, "hint  "+args.PrincipleHint)
		}
		return strings.Join(lines, "\n"), true

	case contracts.RecallMemoriesTool:
		args, ok := decodeToolArguments[struct {
			Query       string `json:"query"`
			AllProjects bool   `json:"all_projects"`
		}](arguments)
		if !ok {
			return "", false
		}
		if args.AllProjects {
			return args.Query + "  · all projects", true
		}
		return args.Query, true

	case contracts.SearchSimilarMemoriesTool, contracts.SearchSimilarExperiencesTool:
		args, ok := decodeToolArguments[contracts.SearchMemoriesArgs](arguments)
		return args.Query, ok

	case contracts.InspectMemoryTool:
		args, ok := decodeToolArguments[struct {
			ID string `json:"id"`
		}](arguments)
		return args.ID, ok

	case contracts.GetMemoryTool, contracts.InfoExperienceTool:
		args, ok := decodeToolArguments[contracts.IDArgs](arguments)
		return args.ID.String(), ok

	case contracts.AddMemoryTool:
		args, ok := decodeToolArguments[contracts.AddMemoryArgs](arguments)
		if !ok {
			return "", false
		}
		return "[" + string(args.Scope) + "] " + args.Title + "\n" + args.Description + "\nevidence  " + args.ExperienceID.String(), true

	case contracts.UpdateMemoryTool:
		args, ok := decodeToolArguments[contracts.UpdateMemoryArgs](arguments)
		if !ok {
			return "", false
		}
		var changed []string
		for _, field := range []struct {
			name string
			set  bool
		}{
			{"title", args.Title != nil}, {"description", args.Description != nil},
			{"condition", args.Condition != nil}, {"exception", args.Exception != nil},
			{"triggers", args.Triggers != nil}, {"tags", args.Tags != nil}, {"body", args.Body != nil},
			{"generalizes", args.Generalizes != nil}, {"move to shared", args.MoveToSharedScope},
		} {
			if field.set {
				changed = append(changed, field.name)
			}
		}
		lines := []string{args.ID.String(), "changes  " + strings.Join(changed, ", ")}
		if args.Title != nil {
			lines = append(lines, "title  "+*args.Title)
		}
		for _, id := range args.AddExperienceIDs {
			lines = append(lines, "evidence  + "+id.String())
		}
		for _, id := range args.RemoveExperienceIDs {
			lines = append(lines, "evidence  - "+id.String())
		}
		return strings.Join(lines, "\n"), true

	case contracts.DeleteMemoryTool, contracts.DeleteExperienceTool:
		args, ok := decodeToolArguments[contracts.DeleteMemoryArgs](arguments)
		if !ok {
			return "", false
		}
		return args.ID.String() + "\nreason  " + args.Reason, true

	case contracts.AddExperienceTool:
		args, ok := decodeToolArguments[contracts.AddExperienceArgs](arguments)
		return args.Summary, ok

	case contracts.GetProjectBriefTool:
		args, ok := decodeToolArguments[contracts.GetProjectBriefArgs](arguments)
		if !ok {
			return "", false
		}
		return briefProject(args.ProjectID), true

	case contracts.UpdateProjectBriefTool:
		args, ok := decodeToolArguments[contracts.ProjectBriefEdit](arguments)
		if !ok {
			return "", false
		}
		lines := []string{briefProject(args.ProjectID) + " · from rev " + strconv.Itoa(args.Revision)}
		if args.TLDR != "" {
			lines = append(lines, "tldr  "+args.TLDR)
		}
		return strings.Join(lines, "\n"), true

	case contracts.CurrentStagedLearningsTool, contracts.ClearStagedLearningsTool, contracts.ConcludeLearningsTool:
		return "", true
	}
	return "", false
}

func briefProject(project uuid.UUID) string {
	if project == uuid.Nil {
		return "this project"
	}
	return "project " + project.String()
}

// learningResultDetail is what a learning tool's result adds under its call:
// the job's report for learn_from_experience, the outcome for a conclusion.
func learningResultDetail(name, output string) string {
	switch contracts.ToolType(name) {
	case contracts.LearnFromExperienceTool:
		return strings.TrimRight(output, "\n")
	case contracts.ConcludeLearningsTool:
		if conclusion, ok := decodeToolArguments[contracts.ConclusionResponse](output); ok {
			return conclusion.Outcome
		}
		return strings.TrimRight(output, "\n")
	}
	return ""
}

// renderLearningResult keeps the report's own line layout: markdown would fold
// its aligned added/updated/deleted rows into one paragraph.
func (m *chatModel) renderLearningResult(text string, width int, failed bool) []string {
	style := m.styles.tool
	if failed {
		style = m.styles.error
	}
	var lines []string
	first, rest, _ := strings.Cut(text, "\n")
	if strings.HasPrefix(first, "["+string(contracts.ExperienceLoopAgent)+" ") {
		lines = append(lines, m.styles.sidecarBadge.Render(xansi.Truncate(first, max(width-2, 1), "…")))
		text = rest
	}
	for _, line := range strings.Split(lipgloss.Wrap(strings.Trim(text, "\n"), width, ""), "\n") {
		if line != "" {
			lines = append(lines, style.Render(line))
		}
	}
	return lines
}

// renderLearningJob draws an experience_loop's first message the way the
// recall block draws a recall: the model reads it as <learning_job> XML.
func (m *chatModel) renderLearningJob(job *contracts.LearningJob, width int) string {
	report := job.Report
	head := "learning job · " + string(report.Kind)
	if report.AppliesTo != "" {
		head += " · applies to " + string(report.AppliesTo)
	}
	indent := lipgloss.Width(recallBrain) + 1
	lines := []string{m.styles.recallIcon.Render(recallBrain) + " " + m.styles.recallTitle.Render(head)}

	var related []string
	for _, id := range report.RelatedMemoryIDs {
		related = append(related, id.String())
	}
	for _, field := range []struct{ label, text string }{
		{"observed", report.Observed},
		{"context", report.Context},
		{"why", report.WhyItMatters},
		{"hint", report.PrincipleHint},
		{"related", strings.Join(related, ", ")},
	} {
		if field.text != "" {
			lines = append(lines, m.labeledLines(field.label, field.text, indent, width)...)
		}
	}

	if len(job.Similar) > 0 {
		lines = append(lines, strings.Repeat(" ", indent)+m.styles.hint.Render("── similar memories ──"))
		for _, hit := range job.Similar {
			lines = append(lines, strings.Repeat(" ", indent+1)+m.styles.recallTitle.Render(hit.Title)+m.styles.recallMeta.Render("  "+hit.Scope))
		}
	}
	if len(job.SimilarExperiences) > 0 {
		lines = append(lines, strings.Repeat(" ", indent)+m.styles.hint.Render("── similar experiences ──"))
		for _, hit := range job.SimilarExperiences {
			lines = append(lines, wrapIndented(hit.Summary, indent+1, width, m.styles.assistant)...)
		}
	}
	if job.Brief != nil {
		lines = append(lines, strings.Repeat(" ", indent)+m.styles.muted.Render("project brief · rev "+strconv.Itoa(job.Brief.Revision)))
	}
	return strings.Join(lines, "\n")
}

// labeledLines puts a fixed-width label before text and keeps wrapped lines
// aligned after it.
func (m *chatModel) labeledLines(label, text string, indent, width int) []string {
	const labelWidth = 10
	lines := wrapIndented(text, indent+labelWidth, width, m.styles.assistant)
	lines[0] = strings.Repeat(" ", indent) + m.styles.recallMeta.Render(fmt.Sprintf("%-*s", labelWidth, label)) + lines[0][indent+labelWidth:]
	return lines
}
