// The human-in-the-loop surface: the reserved band that holds a pending
// decision, and the detail the same decision expands into in the transcript.
// Everything a decision needs to be shown, answered and recorded lives here;
// chat.go only decides when to show it.
package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

// handleApprovalKey routes a key to a pending decision. It reports whether it
// consumed the key; while a reason is being typed every other key belongs to the
// composer, and the transcript scroll keys always work so the context stays
// readable.
func (m *chatModel) handleApprovalKey(key string) (tea.Model, tea.Cmd, bool) {
	if m.approval == nil {
		return m, nil, false
	}
	if m.approvalReason {
		switch key {
		case "esc":
			m.approvalReason = false
			m.composer.SetValue(m.approvalDraft)
			m.composer.CursorEnd()
			m.approvalDraft = ""
			m.refreshComposerState()
			m.reflow()
			return m, nil, true
		case "enter":
			reason := strings.TrimSpace(m.composer.Value())
			m.composer.SetValue(m.approvalDraft)
			m.composer.CursorEnd()
			m.approvalDraft = ""
			return m, m.resolveApproval(contracts.ApprovalConclusion{Decision: contracts.ApprovalDenyWithReason, Reason: reason}), true
		}
		return m, nil, false
	}
	switch key {
	case "left":
		return m, m.moveApprovalChoice(-1), true
	case "right":
		return m, m.moveApprovalChoice(1), true
	case "enter":
		choice := choicesFor(m.approval)[m.approvalChoice]
		if choice.decision == contracts.ApprovalDenyWithReason {
			if isLearningApproval(m.approval) {
				return m, m.openGuidance(), true
			}
			return m, m.typeApprovalReason(), true
		}
		return m, m.resolveApproval(contracts.ApprovalConclusion{Decision: choice.decision}), true
	case "ctrl+g":
		m.approvalShown = !m.approvalShown
		m.refreshTranscript(true)
		m.reflow()
		return m, nil, true
	case "pgup", "pgdown", "ctrl+up", "ctrl+down":
		return m, nil, false
	}
	return m, nil, true
}

// approvalChoice is one answer the band offers: what the server is told, what
// the button says, and the tint that says which answer it is.
type approvalChoice struct {
	decision contracts.ApprovalDecision
	label    string
	tint     color.Color
}

// approvalChoices are the answers, in the order the band draws them. The tints
// are one per answer so the row reads the same on every decision: go, stop, and
// stop with a note.
var approvalChoices = []approvalChoice{
	{decision: contracts.ApprovalApprove, label: "Approve", tint: everforest.Green},
	{decision: contracts.ApprovalDeny, label: "Deny", tint: everforest.Red},
	{decision: contracts.ApprovalDenyWithReason, label: "Deny With Reason", tint: everforest.Orange},
}

var learningChoices = []approvalChoice{
	{decision: contracts.ApprovalApprove, label: "Learn", tint: everforest.Green},
	{decision: contracts.ApprovalDenyWithReason, label: "Guidance", tint: everforest.Orange},
}

func isLearningApproval(approval *Approval) bool {
	return approval != nil && approval.ToolCall != nil && approval.ToolCall.Function.Name == contracts.LearnFromExperienceTool
}

func choicesFor(approval *Approval) []approvalChoice {
	if isLearningApproval(approval) {
		return learningChoices
	}
	return approvalChoices
}

// moveApprovalChoice walks the selection by one button and stops at the ends:
// the row is short enough to read at a glance, so a selection that wrapped would
// only move work that is already done.
func (m *chatModel) moveApprovalChoice(delta int) tea.Cmd {
	m.approvalChoice = max(0, min(m.approvalChoice+delta, len(choicesFor(m.approval))-1))
	m.reflow()
	return m.holdLearningCountdown()
}

// typeApprovalReason hands the composer to the reason, keeping the draft that
// was in it for the turn that resumes afterwards.
func (m *chatModel) typeApprovalReason() tea.Cmd {
	m.approvalReason = true
	m.approvalDraft = m.composer.Value()
	m.composer.Reset()
	m.refreshComposerState()
	m.reflow()
	return nil
}

// resolveApproval answers the pending decision; tool results retain denials and reasons.
func (m *chatModel) resolveApproval(conclusion contracts.ApprovalConclusion) tea.Cmd {
	approval := m.approval
	if approval == nil {
		return nil
	}
	m.approval = nil
	m.approvalShown = false
	m.approvalChoice = 0
	m.approvalReason = false
	m.approvalDraft = ""
	m.refreshComposerState()
	m.refreshTranscript(true)
	m.reflow()
	return resolveApprovalCmd(m.ctx, m.client, approval, conclusion)
}

// showApproval records the pending human decision. It is a reserved block in the
// bottom stack rather than a dialog, so the transcript stays readable while the
// decision is being made.
func (m *chatModel) showApproval(approval *Approval) {
	if m.approval != nil && approval.ID != uuid.Nil && m.approval.ID == approval.ID {
		m.approval = approval
		m.reflow()
		return
	}
	m.approval = approval
	m.guidance = nil
	m.approvalShown = false
	m.approvalChoice = 0
	m.approvalReason = false
	m.approvalDraft = ""
	m.reflow()
}

// clearApproval drops a decision that is no longer ours to make: another client
// answered it, the session concluded, or this client just answered it.
func (m *chatModel) clearApproval() {
	if m.approval == nil {
		return
	}
	m.approval = nil
	m.approvalShown = false
	m.approvalChoice = 0
	m.approvalReason = false
	m.approvalDraft = ""
	m.refreshComposerState()
	m.reflow()
}

// approvalView is the reviewed content of a pending decision: the metadata body,
// the script or diff, and the structured change rows.
type approvalView struct {
	body   string
	script string
	rows   []diffRow
}

// approvalHeading names the block a decision expands into.
const approvalHeading = "Human In the Loop"

func newApprovalView(approval *Approval) approvalView {
	if approval == nil || approval.ToolCall == nil {
		return approvalView{}
	}
	body, script := formatApprovalToolCall(*approval.ToolCall)
	return approvalView{body: body, script: script, rows: approvalDiffRows(*approval.ToolCall)}
}

// approvalDetailBlock is the expanded decision: the heading, the tool it is
// about, then the reviewed content. It joins the transcript, which owns the
// scrolling, rather than crowding the reserved rows of the band.
func (m *chatModel) approvalDetailBlock(width int) string {
	name, _ := approvalSubject(m.approval)
	lines := append([]string{
		fullWidth(m.styles.hitlTitle, width, approvalHeading),
		bandLine(m.styles.hitl, width, m.styles.hitlMuted.Render("tool_call: ")+m.styles.hitlName.Render(name)),
	}, approvalDetailLines(newApprovalView(m.approval), width, m.styles)...)
	return strings.Join(lines, "\n")
}

// hitlView is the reserved block for a pending decision. The first row names the
// tool and previews what it would do; the second carries the answers as
// buttons, with the way to expand the detail right-aligned. It sits between the
// task checklist and the status row, so a blocked turn stays visible without
// covering anything.
func (m *chatModel) hitlView() string {
	if m.approval == nil {
		return ""
	}
	if isLearningApproval(m.approval) {
		return m.learningCard()
	}
	band := m.styles.hitl
	name, preview := approvalSubject(m.approval)
	head := m.styles.hitlFlag.Render(" ⚑ ") + m.styles.hitlName.Render(name)
	first := head
	if room := m.width - lipgloss.Width(head) - 2; room > 8 {
		first += band.Render("  ") + m.styles.hitlBody.Render(truncateLine(preview, room))
	}

	second := band.Render("   ") + m.approvalButtons(band)
	if m.approvalReason {
		// The composer is taking the reason, so the buttons are not live; the row
		// names the mode instead of offering buttons that would only take a click
		// the composer needs for a character.
		second = band.Render("   ") + m.styles.hitlMuted.Render("deny with reason")
	}
	hint := "(←/→ choose · ⏎ answer · ctrl+g detail)"
	switch {
	case m.approvalReason:
		hint = "(⏎ deny · esc back)"
	case m.approvalShown:
		hint = "(←/→ choose · ⏎ answer · ctrl+g collapse)"
	}
	// The hint is the same subdued grey as a muted span: it is an aside, so it
	// stays on the band instead of carving a darker island out of the tint.
	styled := m.styles.hitlMuted.Render(hint)
	if gap := m.width - lipgloss.Width(second) - lipgloss.Width(styled) - 1; gap >= 2 {
		second += band.Render(strings.Repeat(" ", gap)) + styled
	}
	return bandLine(band, m.width, first) + "\n" + bandLine(band, m.width, second)
}

// approvalButtons draws the answers as one button per choice. Every button keeps
// its own tint, so the row says which answer is which; the chosen one is filled
// with that tint, and the rest are dark cells on the band, so the row also says
// which answer enter would take.
func (m *chatModel) approvalButtons(band lipgloss.Style) string {
	row := ""
	for i, choice := range choicesFor(m.approval) {
		if i > 0 {
			row += band.Render(" ")
		}
		style := lipgloss.NewStyle().Background(everforest.Surface).Foreground(choice.tint)
		if i == m.approvalChoice {
			style = lipgloss.NewStyle().Background(choice.tint).Foreground(everforest.Background).Bold(true)
		}
		row += style.Render(" " + choice.label + " ")
	}
	return row
}

// bandLine fills a band row out to the given width with the band's own
// background. The terminal drops the background at every style boundary, so the
// spaces between two styled spans and the tail of the row are holes in the tint
// unless they carry the band themselves.
func bandLine(band lipgloss.Style, width int, row string) string {
	if fill := width - lipgloss.Width(row); fill > 0 {
		return row + band.Render(strings.Repeat(" ", fill))
	}
	return row
}

// approvalSubject is the decision in two pieces: the tool it is about, and the
// one line preview of what it would do.
func approvalSubject(approval *Approval) (name, preview string) {
	if approval == nil || approval.ToolCall == nil {
		return "TOOL", "tool call"
	}
	call := *approval.ToolCall
	return string(call.Function.Name), approvalCompactPreview(call)
}

func approvalCompactPreview(call contracts.ToolCall) string {
	switch contracts.ToolType(call.Function.Name) {
	case contracts.DelegateSidecarLoopTool, contracts.DelegateBackgroundSidecarLoopTool:
		var args struct {
			AgentName string `json:"agent_name"`
			Task      string `json:"task"`
		}
		if json.Unmarshal([]byte(call.Function.Arguments), &args) == nil {
			return args.AgentName + " · task + acceptance script · " + singleLine(args.Task)
		}
	case contracts.ReadTool:
		if preview, ok := readToolCallPreview(call.Function.Arguments); ok {
			return preview
		}
	case contracts.BrowserClientsTool, contracts.BrowserNavigateTool, contracts.BrowserReadTool,
		contracts.BrowserActTool, contracts.BrowserScrollTool:
		if preview, ok := browserToolPreview(call); ok {
			return preview
		}
	case contracts.WriteTool:
		if path, content, ok := decodeWriteArgs(call.Function.Arguments); ok {
			return fmt.Sprintf("%s  (%d lines, %d bytes)", path, textLineCount(content), len([]byte(content)))
		}
	case contracts.EditTool:
		if path, oldText, newText, replaceAll, ok := decodeEditArgs(call.Function.Arguments); ok {
			mode := "first match"
			if replaceAll {
				mode = "every match"
			}
			return fmt.Sprintf("%s  (%s; %d→%d lines, %d→%d bytes)", path, mode,
				textLineCount(oldText), textLineCount(newText), len([]byte(oldText)), len([]byte(newText)))
		}
	}
	return singleLine(toolCallPreview(string(call.Function.Name), call.Function.Arguments))
}

func textLineCount(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

// approvalDetailLines renders the reviewed content for the transcript: the
// metadata first, then the script or the structured diff.
func approvalDetailLines(view approvalView, width int, styles harnessStyles) []string {
	var lines []string
	if view.body != "" {
		lines = append(lines, strings.Split(renderApprovalBody(view.body, width, styles), "\n")...)
	}
	if view.script != "" {
		lines = append(lines, strings.Split(renderApprovalScript(view.script, width, styles), "\n")...)
	}
	if len(view.rows) > 0 {
		if len(lines) > 0 {
			// The separator is part of the band too: a bare empty line would
			// leave the terminal's own background showing through the block.
			lines = append(lines, bandLine(styles.hitl, width, ""))
		}
		oldWidth, newWidth := diffGutterWidths(view.rows)
		codeWidth := max(width-diffGutterWidth(oldWidth, newWidth), 1)
		for _, row := range view.rows {
			lines = append(lines, renderDiffRow(row, oldWidth, newWidth, codeWidth, styles)...)
		}
	}
	return lines
}

// approvalDiffRows returns structured diff rows for edit/write tool calls so the
// review pane can render the same GitHub-style diff as the transcript.
func approvalDiffRows(call contracts.ToolCall) []diffRow {
	switch contracts.ToolType(call.Function.Name) {
	case contracts.EditTool:
		if path, oldText, newText, _, ok := decodeEditArgs(call.Function.Arguments); ok {
			return editDiffRows(path, oldText, newText)
		}
	case contracts.WriteTool:
		if path, content, ok := decodeWriteArgs(call.Function.Arguments); ok {
			return writeDiffRows(path, content)
		}
	}
	return nil
}

func formatApprovalToolCall(call contracts.ToolCall) (string, string) {
	switch contracts.ToolType(call.Function.Name) {
	case contracts.DelegateSidecarLoopTool, contracts.DelegateBackgroundSidecarLoopTool:
		var args struct {
			AgentName        string `json:"agent_name"`
			Task             string `json:"task"`
			Cwd              string `json:"cwd"`
			AcceptanceScript string `json:"acceptance_script"`
			MaxTurns         uint64 `json:"max_turns"`
		}
		if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
			return prettyToolArguments(call.Function.Arguments), ""
		}
		cwd := args.Cwd
		if cwd == "" {
			cwd = "caller workspace"
		}
		body := fmt.Sprintf("SIDECAR  %s\nWORKING DIRECTORY  %s\nTURN BUDGET  %d\n\nTASK\n%s\n\nACCEPTANCE SCRIPT (must be read-only)",
			args.AgentName, cwd, args.MaxTurns, args.Task)
		return body, args.AcceptanceScript
	case contracts.ReadTool:
		preview, ok := readToolCallPreview(call.Function.Arguments)
		if !ok {
			return prettyToolArguments(call.Function.Arguments), ""
		}
		return "SOURCE  " + preview, ""

	case contracts.BrowserClientsTool, contracts.BrowserNavigateTool, contracts.BrowserReadTool,
		contracts.BrowserActTool, contracts.BrowserScrollTool:
		body, ok := browserApprovalBody(call)
		if !ok {
			return prettyToolArguments(call.Function.Arguments), ""
		}
		return body, ""

	case contracts.BashTool:
		var args struct {
			Command string `json:"command"`
			Workdir string `json:"workdir"`
			Timeout *int   `json:"timeout"`
		}
		if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
			return prettyToolArguments(call.Function.Arguments), ""
		}
		workdir := args.Workdir
		if workdir == "" {
			workdir = "workspace root"
		}
		metadata := []string{"The following bash script will be executed.", "", "WORKING DIRECTORY  " + workdir}
		if args.Timeout != nil {
			metadata = append(metadata, fmt.Sprintf("TIMEOUT            %d seconds", *args.Timeout))
		}
		metadata = append(metadata, "", "SCRIPT")
		return strings.Join(metadata, "\n"), args.Command

	case contracts.WriteTool:
		path, content, ok := decodeWriteArgs(call.Function.Arguments)
		if !ok {
			return prettyToolArguments(call.Function.Arguments), ""
		}
		lineCount := 0
		if content != "" {
			lineCount = strings.Count(content, "\n") + 1
		}
		body := fmt.Sprintf("TARGET  %s\nEFFECT  Replace complete file contents\nSIZE    %d lines, %d bytes",
			path, lineCount, len([]byte(content)))
		return body, ""

	case contracts.EditTool:
		path, _, _, replaceAll, ok := decodeEditArgs(call.Function.Arguments)
		if !ok {
			return prettyToolArguments(call.Function.Arguments), ""
		}
		mode := "Replace first exact match"
		if replaceAll {
			mode = "Replace every exact match"
		}
		return fmt.Sprintf("TARGET  %s\nMODE    %s", path, mode), ""
	}

	return prettyToolArguments(call.Function.Arguments), ""
}

func (m *chatModel) handleApprovalUpdate(update ApprovalUpdate) {
	if update.Type == "approval_requested" {
		if update.Approval != nil {
			m.showApproval(update.Approval)
		}
		return
	}
	// Resolved or canceled elsewhere: the decision is no longer ours to make.
	m.clearApproval()
}

func resolveApprovalCmd(ctx context.Context, client Client, approval *Approval, conclusion contracts.ApprovalConclusion) tea.Cmd {
	return func() tea.Msg {
		if approval == nil {
			return approvalResolvedMsg{err: errors.New("approval is unavailable")}
		}
		return approvalResolvedMsg{err: client.ResolveApproval(ctx, *approval, conclusion)}
	}
}

// renderApprovalBody paints the metadata an approval carries — the target, the
// mode, the working directory, the timeout — on the attention band. "SCRIPT" is
// the one section header the harness emits, and it labels the inset
// renderApprovalScript draws underneath; script text never lands in here.
func renderApprovalBody(body string, width int, styles harnessStyles) string {
	var rendered []string
	for _, line := range strings.Split(body, "\n") {
		style := styles.hitlMuted
		if line == "SCRIPT" || line == "TASK" || line == "ACCEPTANCE SCRIPT (must be read-only)" {
			style = styles.active.Background(everforest.AttentionBg).Bold(true)
		}
		rendered = append(rendered, strings.Split(style.Width(width).Render(line), "\n")...)
	}
	return strings.Join(rendered, "\n")
}

// renderApprovalScript highlights a script with the bash lexer on the app
// background rather than the attention band: the code uses the one inset a diff
// uses, and the band is for the decision, not the payload. The chroma style
// names that background on every entry, so no token cuts a hole in the inset.
func renderApprovalScript(script string, width int, styles harnessStyles) string {
	lexer := lexers.Get("bash")
	if lexer != nil {
		iterator, err := chroma.Coalesce(lexer).Tokenise(nil, script)
		if err == nil {
			var highlighted bytes.Buffer
			if err := formatters.TTY16m.Format(&highlighted, approvalBashStyle, iterator); err == nil {
				lineStyle := lipgloss.NewStyle().Background(everforest.Background).Width(width)
				lines := strings.Split(strings.TrimSuffix(highlighted.String(), "\n"), "\n")
				for i := range lines {
					lines[i] = lineStyle.Render(lines[i])
				}
				return strings.Join(lines, "\n")
			}
		}
	}
	return styles.modalBody.Background(everforest.Background).Foreground(everforest.Text).Width(width).Render(script)
}

// approvalBashStyle is the chroma style for a script on the code inset. Every entry
// names that background: chroma resets the terminal at each token boundary, so
// a token that named none would cut a hole in the inset.
var approvalBashStyle = chroma.MustNewStyle("infai-approval-bash", chroma.StyleEntries{
	chroma.Background:      "bg:#272e33",
	chroma.Text:            "#d3c6aa bg:#272e33",
	chroma.Comment:         "#859289 bg:#272e33",
	chroma.CommentPreproc:  "#e69875 bg:#272e33",
	chroma.Keyword:         "#d699b6 bg:#272e33",
	chroma.KeywordReserved: "#d699b6 bg:#272e33",
	chroma.Operator:        "#e67e80 bg:#272e33",
	chroma.Punctuation:     "#859289 bg:#272e33",
	chroma.NameBuiltin:     "#83c092 bg:#272e33",
	chroma.NameFunction:    "#a7c080 bg:#272e33",
	chroma.LiteralNumber:   "#d699b6 bg:#272e33",
	chroma.LiteralString:   "#a7c080 bg:#272e33",
})
