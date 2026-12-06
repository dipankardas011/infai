package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dipankardas011/infai/pkg/agent/store"
)

const personaHint = "This is your persona for " + appName + ": how you work, what you prefer, what " + appName + " should know about you. Every " + appName + " session reads it in its system prompt, and only you ever change it."

type personaSavedMsg struct{ err error }

func personaInput() textarea.Model {
	input := textarea.New()
	input.Placeholder = "e.g. I write Go and prefer terse answers. Ask before large refactors. Never commit for me."
	input.ShowLineNumbers = false
	input.CharLimit = store.MaxPersona
	input.MaxHeight = 0
	input.SetPromptFunc(0, func(textarea.PromptInfo) string { return "" })
	styleTextarea(&input, false)
	return input
}

// showPersonaPage asks for the persona before anything else; what the TUI was
// about to show, and the command it was about to run, wait until it is done.
// §.agents/design/memory.md 1
func (m *chatModel) showPersonaPage() {
	m.afterPersona, m.afterPersonaCmd = m.modal, m.initCmd
	field := promptField{name: "persona", required: true, input: personaInput()}
	m.initCmd = field.input.Focus()
	m.modal = &modalModel{kind: modalPersona, title: "Your persona for " + appName, body: personaHint, promptFields: []promptField{field}}
}

func (m *chatModel) finishPersonaPage() tea.Cmd {
	m.modal, m.afterPersona = m.afterPersona, nil
	cmd := m.afterPersonaCmd
	m.afterPersonaCmd = nil
	m.reflow()
	return cmd
}

func (m *chatModel) handlePersonaKey(msg tea.KeyPressMsg, key string) tea.Cmd {
	page := m.modal
	switch key {
	case "esc":
		return m.finishPersonaPage()
	case "ctrl+s":
		text := strings.TrimSpace(page.promptFields[0].input.Value())
		if text == "" {
			page.errText = "write something first, or esc to skip"
			return nil
		}
		page.errText = ""
		ctx, client := m.ctx, m.client
		return func() tea.Msg { return personaSavedMsg{err: client.SetPersona(ctx, text)} }
	}
	var cmd tea.Cmd
	field := &page.promptFields[0]
	field.input, cmd = field.input.Update(msg)
	return cmd
}

// renderPersonaPage gives the text box half the screen, so a few paragraphs fit
// without scrolling.
func renderPersonaPage(m *modalModel, width, height int, styles harnessStyles) string {
	inner := max(width-4, 1)
	field := &m.promptFields[0]
	field.input.SetWidth(contentWidth(styles.composer, inner))
	field.input.SetHeight(max(height/2-styles.composer.GetVerticalFrameSize(), 1))

	header := styles.heading(m.title, everforest.Background) + "\n" + styles.screenBody.Width(inner).Render(m.body)
	box := styles.composer.Width(inner).Render(field.input.View())
	count := styles.inactive.Render(fmt.Sprintf("%d/%d", utf8.RuneCountInString(field.input.Value()), store.MaxPersona))
	footer := styles.inactive.Render(ansi.Truncate("ctrl+s save  ·  esc skip for now (asked again next time)", inner, "…"))
	if m.errText != "" {
		footer = styles.error.Render(ansi.Truncate(m.errText, inner, "…"))
	}
	page := strings.Join([]string{header, "", box, count, "", footer}, "\n")
	return lipgloss.NewStyle().Padding(1, 2).Width(width).Height(height).MaxHeight(height).Render(page)
}

// needsPersona is true only when the server says there is no persona; an
// error, such as an older server without the route, leaves the user alone.
func needsPersona(ctx context.Context, client Client) bool {
	has, err := client.HasPersona(ctx)
	return err == nil && !has
}
