package tui

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

// recallBrain is the Nerd Font brain (nf-md-brain); the TUI already assumes a
// Nerd Font for its tool markers.
const recallBrain = "\U000F09D1"

// recallHeadings goes from the full heading to the shortest, so a narrow
// screen drops detail instead of wrapping the rule.
func recallHeadings(recall *contracts.MemoryRecall) []string {
	count := fmt.Sprintf("%d memories", len(recall.Memories))
	if len(recall.Memories) == 1 {
		count = "1 memory"
	}
	full, short := "harness added "+count, count
	if recall.More > 0 {
		full += fmt.Sprintf(" · %d more left out", recall.More)
		short += fmt.Sprintf(" · %d left out", recall.More)
	}
	return []string{full, short, count}
}

// recallReason is why a memory came up: ⌕ the words it was found by, or ⇡
// the memory it is the general rule of.
func recallReason(recall *contracts.MemoryRecall, memory contracts.RecalledMemory) (symbol, reason string) {
	if memory.BroaderOf == uuid.Nil {
		return "⌕", strings.Join(memory.Matched, ", ")
	}
	for _, narrow := range recall.Memories {
		if narrow.ID == memory.BroaderOf {
			return "⇡", "general rule of " + narrow.Title
		}
	}
	return "⇡", "general rule"
}

// renderMemoryRecall shows, under the human message, exactly what the harness
// appended to it for the model.
func (m *chatModel) renderMemoryRecall(recall *contracts.MemoryRecall, width int) string {
	if recall == nil || len(recall.Memories) == 0 {
		return ""
	}
	indent := lipgloss.Width("●") + 1
	lines := m.recallHeadingLines(recall, indent, width)
	for _, memory := range recall.Memories {
		lines = append(lines, m.recallTitleLines(recall, memory, indent+1, width)...)
		lines = append(lines, wrapIndented(memory.Description, indent+3, width, m.styles.assistant)...)
		lines = append(lines, markedLines(m.styles.recallMeta.Render("⤷"), memory.Condition, indent+3, width, m.styles.muted)...)
		if memory.Exception != "" {
			lines = append(lines, markedLines(m.styles.recallWarn.Render("!"), memory.Exception, indent+3, width, m.styles.muted)...)
		}
	}
	return strings.Join(lines, "\n")
}

// recallHeadingLines draws the rule with the brain and label on it: the label
// stands out, the rule stays quiet.
func (m *chatModel) recallHeadingLines(recall *contracts.MemoryRecall, indent, width int) []string {
	headings := recallHeadings(recall)
	for _, h := range headings {
		label := recallBrain + " " + h
		fill := width - indent - lipgloss.Width("── "+label+" ")
		if fill >= 2 {
			return []string{strings.Repeat(" ", indent) + m.styles.hint.Render("── ") + m.styles.recallIcon.Render(recallBrain) + m.styles.hint.Render(" "+h+" "+strings.Repeat("─", fill))}
		}
	}
	return wrapIndented(recallBrain+" "+headings[len(headings)-1], indent, width, m.styles.hint)
}

// recallTitleLines puts the reason beside the title when both fit, and under
// it on a narrow screen.
func (m *chatModel) recallTitleLines(recall *contracts.MemoryRecall, memory contracts.RecalledMemory, indent, width int) []string {
	symbol, reason := recallReason(recall, memory)
	plain := memory.Scope + " · " + symbol + " " + reason
	if gap := width - indent - lipgloss.Width(memory.Title) - lipgloss.Width(plain); gap >= 2 {
		styled := m.styles.recallMeta.Render(memory.Scope+" · ") + m.styles.recallWhy.Render(symbol) + m.styles.recallMeta.Render(" "+reason)
		return []string{strings.Repeat(" ", indent) + m.styles.recallTitle.Render(memory.Title) + strings.Repeat(" ", gap) + styled}
	}
	lines := wrapIndented(memory.Title, indent, width, m.styles.recallTitle)
	lines = append(lines, wrapIndented(memory.Scope, indent+2, width, m.styles.recallMeta)...)
	return append(lines, markedLines(m.styles.recallWhy.Render(symbol), reason, indent+2, width, m.styles.recallMeta)...)
}

// markedLines starts text with a one-cell marker and keeps wrapped lines
// aligned after it.
func markedLines(marker, text string, indent, width int, style lipgloss.Style) []string {
	lines := wrapIndented(text, indent+2, width, style)
	lines[0] = strings.Repeat(" ", indent) + marker + " " + lines[0][indent+2:]
	return lines
}

func wrapIndented(text string, indent, width int, style lipgloss.Style) []string {
	pad := strings.Repeat(" ", indent)
	lines := strings.Split(lipgloss.Wrap(text, max(width-indent, 1), ""), "\n")
	for i, line := range lines {
		lines[i] = pad + style.Render(line)
	}
	return lines
}

// printMemoryRecall is the REPL's form; the terminal does the wrapping.
func printMemoryRecall(out io.Writer, recall *contracts.MemoryRecall) {
	if recall == nil || len(recall.Memories) == 0 {
		return
	}
	cTree.Fprint(out, "  ── ")
	cSystem.Fprint(out, recallBrain)
	cTree.Fprintln(out, " "+recallHeadings(recall)[0])
	for _, memory := range recall.Memories {
		symbol, reason := recallReason(recall, memory)
		fmt.Fprintf(out, "   %s  ", memory.Title)
		cSkill.Fprint(out, memory.Scope+" · ")
		cEvent.Fprint(out, symbol)
		cSkill.Fprintln(out, " "+reason)
		fmt.Fprintf(out, "     %s\n", memory.Description)
		cSkill.Fprint(out, "     ⤷ ")
		cThinking.Fprintln(out, memory.Condition)
		if memory.Exception != "" {
			cEvent.Fprint(out, "     ! ")
			cThinking.Fprintln(out, memory.Exception)
		}
	}
}
