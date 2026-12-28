package tui

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

type guidanceField struct {
	label string
	note  string
	limit int
	input textarea.Model
}

type guidanceForm struct {
	fields [2]guidanceField
	focus  int
	open   bool
}

func newGuidanceField(label, note, placeholder string, limit int) guidanceField {
	input := textarea.New()
	input.Placeholder = placeholder
	input.ShowLineNumbers = false
	input.DynamicHeight = true
	input.MinHeight = 1
	input.MaxHeight = 3
	input.MaxContentHeight = limit
	input.KeyMap.InsertNewline.SetKeys("shift+enter", "alt+enter", "ctrl+j")
	input.SetPromptFunc(0, func(textarea.PromptInfo) string { return "" })
	styleTextarea(&input, false)
	return guidanceField{label: label, note: note, limit: limit, input: input}
}

func newGuidanceForm() *guidanceForm {
	return &guidanceForm{fields: [2]guidanceField{
		newGuidanceField("What is wrong?", "required", "what the agent got wrong", contracts.MaxGuidanceWrong),
		newGuidanceField("What should it understand instead?", "optional", "the right lesson, or: don't save this", contracts.MaxGuidanceInstead),
	}}
}

func (f *guidanceForm) answer(field int) string {
	return strings.TrimSpace(f.fields[field].input.Value())
}

func (f *guidanceForm) focusOn(field int) tea.Cmd {
	f.fields[1-field].input.Blur()
	f.focus = field
	return f.fields[field].input.Focus()
}

func (f *guidanceForm) update(msg tea.Msg) tea.Cmd {
	field := &f.fields[f.focus]
	var cmd tea.Cmd
	field.input, cmd = field.input.Update(msg)
	if text := []rune(field.input.Value()); len(text) > field.limit {
		field.input.SetValue(string(text[:field.limit]))
	}
	return cmd
}

func (m *chatModel) guidanceOpen() bool {
	return isLearningApproval(m.approval) && m.guidance != nil && m.guidance.open
}

func (m *chatModel) openGuidance() tea.Cmd {
	if m.guidance == nil {
		m.guidance = newGuidanceForm()
	}
	m.guidance.open = true
	cmd := m.guidance.focusOn(m.guidance.focus)
	m.reflow()
	return cmd
}

func (m *chatModel) handleGuidanceKey(msg tea.KeyPressMsg) (cmd tea.Cmd, handled bool) {
	form := m.guidance
	switch msg.String() {
	case "pgup", "pgdown", "ctrl+up", "ctrl+down":
		return nil, false
	case "ctrl+g":
		m.approvalShown = !m.approvalShown
		m.refreshTranscript(true)
	case "esc":
		form.open = false
	case "tab", "shift+tab":
		cmd = form.focusOn(1 - form.focus)
	case "enter":
		switch {
		case form.answer(0) == "":
			cmd = form.focusOn(0)
		case form.focus == 0:
			cmd = form.focusOn(1)
		default:
			return m.resolveApproval(contracts.ApprovalConclusion{
				Decision: contracts.ApprovalDenyWithReason,
				Guidance: &contracts.LearningGuidance{Wrong: form.answer(0), Instead: form.answer(1)},
			}), true
		}
	default:
		cmd = form.update(msg)
	}
	m.reflow()
	return cmd, true
}

type learningCountdownMsg struct{}

func (m *chatModel) learningCountdownCmd() tea.Cmd {
	if m.approval == nil || m.approval.ExpiresAt == nil || time.Until(*m.approval.ExpiresAt) <= 0 {
		return nil
	}
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return learningCountdownMsg{} })
}

func (m *chatModel) holdLearningCountdown() tea.Cmd {
	if m.approval == nil || m.approval.ExpiresAt == nil || m.approval.holdSent {
		return nil
	}
	m.approval.holdSent = true
	return resolveApprovalCmd(m.ctx, m.client, m.approval, contracts.ApprovalConclusion{Decision: contracts.ApprovalHold})
}

func (m *chatModel) learningCard() string {
	arguments := m.approval.ToolCall.Function.Arguments
	report, ok := decodeToolArguments[contracts.LearnFromExperienceArgs](arguments)
	if !ok {
		report.Observed = arguments
	}

	inner := max(m.width-4, 1)
	text := styledLines(singleLine(report.Observed), inner, m.styles.assistant)
	if report.WhyItMatters != "" {
		text = append(text, styledLines("Why: "+singleLine(report.WhyItMatters), inner, m.styles.muted)...)
	}

	rows := m.learningCardRows() - 2
	gap := []string{""}
	controls := m.learningControls(inner, false)
	if rows-len(controls)-len(gap) < min(len(text), 2) {
		gap, controls = nil, m.learningControls(inner, true)
	}
	if room := max(rows-len(controls)-len(gap), 1); len(text) > room {
		text = text[:room]
		if room > 1 {
			text[room-1] = m.styles.hint.Render("… ctrl+g shows everything")
		}
	}

	title := "Learn from this?"
	if m.guidanceOpen() {
		title = "Guide the agent"
	}
	if m.approval.ExpiresAt != nil {
		seconds := max(math.Ceil(time.Until(*m.approval.ExpiresAt).Seconds()), 0)
		countdown := fmt.Sprintf("Learning in %.0fs", seconds)
		if m.guidanceOpen() {
			countdown = title + " · " + countdown
		}
		title = countdown
	}
	lines := append(append(text, gap...), controls...)
	return m.titledCard(title, strings.ReplaceAll(string(report.Kind), "_", " "), lines)
}

func (m *chatModel) learningCardRows() int {
	rest := 0
	for _, view := range []string{m.headerView(), m.checklistView(), m.sessionRowView(), m.attachmentsView(), m.statusView()} {
		rest += intrinsicHeight(view)
	}
	return m.height - rest - max(m.height/4, 3)
}

func (m *chatModel) learningControls(width int, compact bool) []string {
	if !m.guidanceOpen() {
		buttons := m.approvalButtons(lipgloss.NewStyle())
		hint := "←/→ choose · ⏎ select · ctrl+g details"
		if m.approval.ExpiresAt != nil {
			hint = "←/→ stop · ⏎ learn now · ctrl+g details"
			if lipgloss.Width(buttons)+lipgloss.Width(hint)+2 > width {
				hint = "←/→ stop"
			}
		}
		return []string{spread(buttons, m.styles.hint.Render(hint), width)}
	}

	var lines []string
	for i := range m.guidance.fields {
		lines = append(lines, m.guidanceFieldLines(i, width, compact)...)
		if !compact {
			lines = append(lines, "")
		}
	}
	next := "⏎ next"
	if m.guidance.focus == 1 {
		next = "⏎ send"
	}
	return append(lines, m.styles.hint.Render("tab switch · "+next+" · esc back"))
}

func (m *chatModel) guidanceFieldLines(index, width int, compact bool) []string {
	field := &m.guidance.fields[index]
	focused := index == m.guidance.focus

	labelStyle, barStyle, bar := m.styles.muted, m.styles.tokenRest, "│ "
	if focused {
		labelStyle, barStyle, bar = m.styles.sessionName, m.styles.active, "┃ "
	}

	used := utf8.RuneCountInString(field.input.Value())
	counterStyle := m.styles.hint
	if used >= field.limit {
		counterStyle = m.styles.statusWaiting
	}
	counter := counterStyle.Render(fmt.Sprintf("%d/%d", used, field.limit))
	label := labelStyle.Render(field.label) + m.styles.hint.Render("  "+field.note)

	if compact && !focused {
		if answer := m.guidance.answer(index); answer != "" {
			room := max(width-lipgloss.Width(field.label)-lipgloss.Width(counter)-4, 1)
			label = labelStyle.Render(field.label) + "  " + m.styles.assistant.Render(xansi.Truncate(singleLine(answer), room, "…"))
		}
		return []string{spread(label, counter, width)}
	}

	field.input.SetWidth(max(width-2, 1))
	lines := []string{spread(label, counter, width)}
	for _, line := range strings.Split(field.input.View(), "\n") {
		lines = append(lines, barStyle.Render(bar)+line)
	}
	return lines
}

func (m *chatModel) titledCard(title, tag string, lines []string) string {
	edge := m.styles.statusBusy.Bold(false)
	inner := max(m.width-4, 1)

	head := m.styles.statusBusy.Render("⚑ "+title) + " "
	tail := ""
	if tag != "" {
		tail = " " + m.styles.muted.Render(tag)
	}
	if lipgloss.Width(head)+lipgloss.Width(tail) > inner {
		tail = ""
	}
	head = xansi.Truncate(head, inner, "")
	line := strings.Repeat("─", max(inner-lipgloss.Width(head)-lipgloss.Width(tail), 0))

	rows := []string{edge.Render("╭ ") + head + edge.Render(line) + tail + edge.Render(" ╮")}
	for _, content := range lines {
		content = xansi.Truncate(content, inner, "…")
		pad := strings.Repeat(" ", max(inner-lipgloss.Width(content), 0))
		rows = append(rows, edge.Render("│ ")+content+pad+edge.Render(" │"))
	}
	return strings.Join(append(rows, edge.Render("╰"+strings.Repeat("─", inner+2)+"╯")), "\n")
}

func styledLines(text string, width int, style lipgloss.Style) []string {
	lines := strings.Split(lipgloss.Wrap(text, width, ""), "\n")
	for i := range lines {
		lines[i] = style.Render(lines[i])
	}
	return lines
}

func spread(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + right
}
