package tui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

const sessionNameHint = "You can rename it later; a name helps you organise your sessions."

const (
	nameField = iota
	projectField
)

// projectChoices is what a new session in this folder is offered: every
// project, the one to preselect, and the name a new project would take.
type projectChoices struct {
	projects  []store.Project
	preselect uuid.UUID // uuid.Nil preselects a new project
	newName   string
}

// workingDir is the folder a new session runs in, resolved the way the session
// stores it, so it compares equal to the Cwd of earlier sessions here.
func workingDir() string {
	cwd, _ := os.Getwd()
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		return resolved
	}
	return cwd
}

func folderProjectName(cwd string) string {
	switch name := filepath.Base(filepath.Clean(cwd)); name {
	case "/":
		return "root"
	case ".":
		return "Unnamed project"
	default:
		return name
	}
}

// newProjectChoices preselects the project of the newest top-level session that
// ran in cwd, else the project already named after the folder. With neither,
// a new project named after the folder is preselected. §.agents/design/memory.md 4
func newProjectChoices(projects []store.Project, sessions []contracts.SessionSummary, cwd string) projectChoices {
	choices := projectChoices{projects: projects, newName: folderProjectName(cwd)}
	// sessions arrive newest first.
	for _, s := range sessions {
		if s.ParentID == uuid.Nil && s.Cwd == cwd && s.ProjectID != uuid.Nil {
			choices.preselect = s.ProjectID
			return choices
		}
	}
	if i := slices.IndexFunc(projects, func(p store.Project) bool { return strings.EqualFold(p.Name, choices.newName) }); i >= 0 {
		choices.preselect = projects[i].ID
	}
	return choices
}

func loadProjectChoices(ctx context.Context, client Client) (projectChoices, error) {
	projects, err := client.ListProjects(ctx)
	if err != nil {
		return projectChoices{}, err
	}
	sessions, err := client.ListSessions(ctx)
	if err != nil {
		return projectChoices{}, err
	}
	return newProjectChoices(projects, sessions, workingDir()), nil
}

type projectsListedMsg struct {
	choices projectChoices
	err     error
}

func listProjectsCmd(ctx context.Context, client Client) tea.Cmd {
	return func() tea.Msg {
		choices, err := loadProjectChoices(ctx, client)
		return projectsListedMsg{choices: choices, err: err}
	}
}

func (m *chatModel) startNewSession() tea.Cmd {
	m.modal = loadingModal("Loading projects", "the projects a session can join")
	return listProjectsCmd(m.ctx, m.client)
}

func nameInput(value string) textarea.Model {
	input := promptArgInput("", "")
	input.CharLimit = contracts.MaxNameLength
	input.SetValue(value)
	return input
}

func (m *chatModel) showNewSessionPage(choices projectChoices) {
	options := []modalOption{{label: "+ New project"}}
	selected := 0
	for _, p := range choices.projects {
		if p.ID == choices.preselect {
			selected = len(options)
		}
		options = append(options, modalOption{label: p.Name, project: p.ID})
	}
	m.modal = &modalModel{
		kind: modalNewSession, options: options, selected: selected,
		promptFields: []promptField{
			nameField:    {name: "session name", required: true, input: nameInput("")},
			projectField: {name: "project name", required: true, input: nameInput(choices.newName)},
		},
	}
	m.modal.layoutPromptArgs(m.width)
	m.reflow()
}

func (m *modalModel) newProjectSelected() bool {
	return m.options[m.selected].project == uuid.Nil
}

func (m *modalModel) fieldValue(i int) string {
	return strings.TrimSpace(m.promptFields[i].input.Value())
}

// handleNewSessionKey: typing goes to the focused name, ↑/↓ pick the project,
// tab moves between the two names while a new project is picked.
func (m *chatModel) handleNewSessionKey(msg tea.KeyPressMsg, key string) tea.Cmd {
	page := m.modal
	if page.quitArmed {
		switch key {
		case "y", "Y":
			m.openSessionList()
			return listSessionsCmd(m.ctx, m.client)
		case "n", "N", "esc":
			page.quitArmed = false
		}
		return nil
	}

	switch key {
	case "esc":
		page.quitArmed = true
		return nil
	case "enter":
		return m.submitNewSession()
	case "up":
		page.move(-1)
	case "down":
		page.move(1)
	case "tab", "shift+tab":
		if page.newProjectSelected() {
			page.promptFocus = projectField - page.promptFocus
		}
	default:
		var cmd tea.Cmd
		field := &page.promptFields[page.promptFocus]
		field.input, cmd = field.input.Update(msg)
		return cmd
	}
	if !page.newProjectSelected() {
		page.promptFocus = nameField
	}
	page.layoutPromptArgs(m.width)
	return nil
}

func (m *chatModel) submitNewSession() tea.Cmd {
	page := m.modal
	opts := SessionCreateOptions{Name: page.fieldValue(nameField)}
	if opts.Name == "" {
		page.promptFocus = nameField
		page.layoutPromptArgs(m.width)
		return nil
	}
	if page.newProjectSelected() {
		name := page.fieldValue(projectField)
		if name == "" {
			page.promptFocus = projectField
			page.layoutPromptArgs(m.width)
			return nil
		}
		opts.NewProjectName = &name
	} else {
		opts.ProjectID = page.options[page.selected].project
	}
	m.newSession = opts
	m.modal = loadingModal("Loading models", "the model providers and the models they offer")
	return listProvidersCmd(m.ctx, m.client, false)
}

// renderNewSessionPage: the session name, then the project list, which scrolls
// in whatever height the name and the new project's name leave it.
func renderNewSessionPage(m *modalModel, width, height int, styles harnessStyles) string {
	contentWidth := max(width-4, 1)
	innerWidth := max(contentWidth-4, 1)
	m.layoutPromptArgs(width)

	header := fullWidth(lipgloss.NewStyle().Padding(1, 2), width,
		styles.heading("New session", everforest.Background)+"\n"+
			styles.screenBody.Width(contentWidth).Render("Name the session and choose its project, then pick a model."))

	hint := func(text string, field promptField) string {
		count := fmt.Sprintf("%d/%d", utf8.RuneCountInString(field.input.Value()), contracts.MaxNameLength)
		return styles.inactive.Render(ansi.Truncate("  "+text+"  "+count, contentWidth, "…"))
	}
	nameBlank := m.fieldValue(nameField) == ""
	name := m.promptFields[nameField]
	top := fieldRow(name.name, true, m.promptFocus == nameField, nameBlank, name.input.View(), innerWidth, contentWidth, styles)
	top = append(top, hint(sessionNameHint, name), "", styles.screenRow.Render("  project *"))
	topBlock := strings.Join(top, "\n")

	newProject := m.newProjectSelected()
	projectBlank := newProject && m.fieldValue(projectField) == ""
	bottomBlock := ""
	if newProject {
		project := m.promptFields[projectField]
		bottom := fieldRow(project.name, true, m.promptFocus == projectField, projectBlank, project.input.View(), innerWidth, contentWidth, styles)
		bottom = append(bottom, hint("Project names are unique; you can rename it later.", project))
		bottomBlock = "\n" + strings.Join(bottom, "\n")
	}

	keys := "↑/↓ project  ·  enter continue  ·  esc cancel"
	if newProject {
		keys = "↑/↓ project  ·  tab switch name  ·  enter continue  ·  esc cancel"
	}
	footerText, footerStyle := keys, styles.inactive
	switch {
	case m.quitArmed:
		footerText, footerStyle = "Quit new session? What you typed is dropped.  y quit  ·  n stay", styles.error
	case nameBlank:
		footerText, footerStyle = "fill session name  ·  "+keys, styles.error
	case projectBlank:
		footerText, footerStyle = "fill project name  ·  "+keys, styles.error
	}
	footerFor := func(text string) string {
		return fullWidth(lipgloss.NewStyle().Padding(0, 2), width, footerStyle.Render(ansi.Truncate(text, contentWidth, "…")))
	}

	tracks := layoutRows(width, height, intrinsic(header), fill(), intrinsic(footerFor(footerText)))
	used := lipgloss.Height(topBlock)
	if bottomBlock != "" {
		used += lipgloss.Height(bottomBlock)
	}
	capacity := max(tracks[1].height-used, 1)
	start, end := visibleRange(len(m.options), m.selected, capacity)
	overflow := len(m.options) > capacity

	rowWidth := contentWidth
	if overflow {
		rowWidth = max(contentWidth-1, 1) // the scrollbar's column
	}
	rows := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		rowStyle, prefix := styles.screenRow, "  "
		if i == m.selected {
			rowStyle, prefix = styles.screenSel, "› "
		}
		rows = append(rows, rowStyle.Width(rowWidth).Render(ansi.Truncate(prefix+m.options[i].label, rowWidth, "…")))
	}
	list := strings.Join(rows, "\n")
	if overflow {
		pos := float64(start) / float64(len(m.options)-capacity)
		bar := scrollbar(end-start, pos, float64(capacity)/float64(len(m.options)), styles.scrollTrack, styles.scrollThumb)
		list = lipgloss.JoinHorizontal(lipgloss.Top, list, bar)
		if !m.quitArmed {
			footerText = fmt.Sprintf("%d-%d of %d projects  ·  ", start+1, end, len(m.options)) + footerText
		}
	}

	parts := []string{
		header,
		fullWidth(lipgloss.NewStyle().Padding(0, 2), width, topBlock+"\n"+list+bottomBlock),
		footerFor(footerText),
	}
	for i := range parts {
		parts[i] = fitArea(tracks[i], parts[i])
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

// readLine prompts and returns the trimmed answer; io.EOF when input ends.
func readLine(out io.Writer, scan *bufio.Scanner, prompt string) (string, error) {
	cPrompt.Fprint(out, prompt)
	if !scan.Scan() {
		if err := scan.Err(); err != nil {
			return "", err
		}
		return "", io.EOF
	}
	return strings.TrimSpace(scan.Text()), nil
}

func checkName(what, name string) error {
	switch {
	case name == "":
		return fmt.Errorf("a %s is required", what)
	case utf8.RuneCountInString(name) > contracts.MaxNameLength:
		return fmt.Errorf("a %s is at most %d characters", what, contracts.MaxNameLength)
	}
	return nil
}

// promptSessionName and promptProject are the REPL's new-session screens.
func promptSessionName(out io.Writer, scan *bufio.Scanner) (string, error) {
	cSystem.Fprintln(out, sessionNameHint)
	name, err := readLine(out, scan, "session name: ")
	if err != nil {
		return "", err
	}
	return name, checkName("session name", name)
}

// promptProject fills opts' project: the marked row on an empty answer, and for
// a new project the folder's name on an empty name.
func promptProject(ctx context.Context, c Client, out io.Writer, scan *bufio.Scanner, opts *SessionCreateOptions) error {
	choices, err := loadProjectChoices(ctx, c)
	if err != nil {
		return err
	}
	mark := func(id uuid.UUID) string {
		if id == choices.preselect {
			return "*"
		}
		return " "
	}
	cPrompt.Fprintln(out, "select a project (enter takes the one marked *):")
	fmt.Fprintf(out, "%s 0  new project %q\n", mark(uuid.Nil), choices.newName)
	for i, p := range choices.projects {
		fmt.Fprintf(out, "%s %d  %s\n", mark(p.ID), i+1, p.Name)
	}
	choice, err := readLine(out, scan, "> ")
	if err != nil {
		return err
	}

	project := choices.preselect
	if choice != "" {
		idx, err := strconv.Atoi(choice)
		if err != nil || idx < 0 || idx > len(choices.projects) {
			return fmt.Errorf("invalid selection %q", choice)
		}
		project = uuid.Nil
		if idx > 0 {
			project = choices.projects[idx-1].ID
		}
	}
	if project != uuid.Nil {
		opts.ProjectID = project
		return nil
	}

	name, err := readLine(out, scan, fmt.Sprintf("project name [%s]: ", choices.newName))
	if err != nil {
		return err
	}
	if name == "" {
		name = choices.newName
	}
	if err := checkName("project name", name); err != nil {
		return err
	}
	opts.NewProjectName = &name
	return nil
}
