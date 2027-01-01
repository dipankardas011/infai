package tui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/aymanbagabas/go-udiff"
	xansi "github.com/charmbracelet/x/ansi"
	"github.com/dipankardas011/infai/pkg/agent/auditor"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/glue"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/agent/vision"
	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
	"github.com/sergi/go-diff/diffmatchpatch"
)

// block is one entry in the transcript. A tool call is a single block: the call's
// own preview, then the result that answers it, once it lands — toolDetail holds
// what came back, and the block's marker carries how it ended.
type block struct {
	role          string
	text          string
	recall        *contracts.MemoryRecall
	briefRevision int
	learningJob   *contracts.LearningJob
	imageCount    int
	artifactCount int
	artifacts     []contracts.Artifact
	toolKind      string
	toolStatus    string
	toolName      string
	toolArgs      string
	toolDetail    string
	evalPassed    bool
	rendered      string
	renderedWidth int
	renderedLines int
	renderedValid bool
}

type chatModel struct {
	ctx    context.Context
	client Client
	styles harnessStyles

	// newSession collects the new-session screens' answers until the model is
	// chosen and the session is created.
	newSession SessionCreateOptions

	session           store.SessionMeta
	parentName        string
	parentAgentKind   contracts.AgentKind
	contextWindow     uint64
	thinking          contracts.InfaiThinkingLevel
	availableThinking []contracts.InfaiThinkingLevel
	// activePolicy is the tool policy the engine checks tool calls against;
	// availablePolicies is every policy the session can switch to, in the
	// order Shift+Tab cycles them.
	activePolicy      string
	availablePolicies []string
	// policyFlash lights the policy chip for one moment after a switch;
	// policyFlashID keeps an older timer from clearing a newer flash.
	policyFlash   bool
	policyFlashID uint64
	modalities    []contracts.LLMSupportedModality
	pending       []contracts.ImageInput
	clipboard     Clipboard
	// pendingSends holds the client-message ids this client has sent while the
	// session was already working, and has not yet seen it take from its inbox.
	// A send that opens the turn is queued behind nothing, so it is never
	// counted: the queue chip would otherwise flash on every idle prompt. The
	// session owns the queue, so the count is the only thing the client can
	// honestly say about it: one is added before the request leaves and one is
	// retired by the id the inbox echo carries back.
	pendingSends *ds.Set[string]
	used         uint64
	// lastUsage is the provider's own accounting for the turn this client saw
	// finish. It is the live half of what the stats page draws; the session's
	// saved report covers a client that joined after the turn.
	lastUsage *contracts.TokenUsage
	// relativeIdentities names the sessions this one hangs off and owns, by id:
	// their ids are all the session's own metadata carries, so the engine is
	// asked who they are. A live report covers the rest, and relativeIdentityErr
	// remembers an answer that never came, so the page can say why a session is
	// drawn as a bare id rather than looking like it has no name.
	relativeIdentities  map[uuid.UUID]contracts.SessionIdentity
	relativeIdentityErr error
	// project is the session's project as projects.json last named it to the
	// stats page; projectErr is why it could not be named.
	project    store.Project
	projectErr error
	blocks     []block

	width    int
	height   int
	areas    []rowArea
	viewport viewport.Model
	anchor   transcriptAnchor
	// transcriptOffset is the viewport content line its first row shows, and
	// badgeHits are the artifact chips the last assembled window drew.
	transcriptOffset int
	badgeHits        []badgeHit
	// window is the last assembled transcript window and windowLines its rows,
	// kept so a mouse position can be named as a block, a line and a column.
	window      transcriptWindow
	windowLines []string
	// selection is the mouse drag over the transcript, and selecting is the
	// drag still in flight. A finished selection stays lit until the next press.
	selection *selection
	selecting bool
	// copyGeneration identifies the newest released selection; copyCancel stops
	// an older clipboard helper so it cannot finish after and replace newer text.
	copyGeneration uint64
	copyCancel     context.CancelFunc
	// dragX and dragY are where the pointer last was, which is what an edge
	// scroll reads to keep the cursor under it; dragScrolling is the edge timer.
	dragX, dragY  int
	dragScrolling bool
	// turnTextBlock is the assistant block this turn's text landed in, so a
	// produced image joins that block instead of opening one of its own.
	turnTextBlock   int
	composer        textarea.Model
	checklist       contracts.TaskChecklistState
	checklistScroll int // first visible item index, default bottom
	status          contracts.SessionStatus
	// sidecars is the latest status reported by each session this one
	sidecars                []contracts.ChildStatus
	sidecarScroll           int // first visible sidecar index, default bottom
	sidecarsSession         uuid.UUID
	relatedSessionSelection uuid.UUID
	approval                *Approval
	approvalShown           bool
	approvalChoice          int
	composerWaiting         bool
	approvalReason          bool
	approvalDraft           string
	guidance                *guidanceForm
	tailKey                 tailKey
	tailRendered            string
	tailLines               int
	tailValid               bool
	modal                   *modalModel
	commandMenu             bool
	commandSelection        int
	mcpPrompts              []contracts.MCPPrompt
	mcpResources            []contracts.MCPResource
	mcpStatus               []contracts.MCPServerStatus
	availableTools          []contracts.Tool
	availableSkills         []contracts.Skill
	filePicker              *filePicker
	resourcePicker          *resourcePicker
	// files is the workspace listing the @ picker is filled from. The walk
	// streams it in batches off the update loop, and it lives only as long as
	// the picker is open: submit resolves references with a stat, not a listing.
	files       []string
	filesScan   string
	filesStream <-chan []string
	filesCancel context.CancelFunc
	scanFiles   func(string, func([]string) bool)
	// matchRunning and matchDirty coalesce picker matching: one scan runs at a
	// time, and an input that arrives mid-scan re-runs it once with the newest
	// listing and query. matchCancel stops a scan whose answer is already stale,
	// and matchGen is the only generation a result may carry: it spans pickers,
	// so a scan from a closed picker cannot land on a newer one.
	matchRunning bool
	matchDirty   bool
	matchCancel  *atomic.Bool
	matchGen     uint64

	working           bool
	workBegan         time.Time
	workStatus        string
	cancelArmed       bool
	cancelArmID       uint64
	cancelStatus      string
	sessionCancel     context.CancelFunc
	sessionStream     chan tea.Msg
	sessionObserverID uint64
	initCmd           tea.Cmd
	// afterPersona and afterPersonaCmd are what the persona page holds back.
	afterPersona    *modalModel
	afterPersonaCmd tea.Cmd
	streaming       bool
	streamingAt     int
	// toolCallBlocks is where each call's block is, so the result that answers it
	// can be folded into it. A call with no block of its own — a skill load —
	// maps to -1.
	toolCallBlocks map[string]int
	skillNames     map[string]string
}

type sessionViewMsg struct {
	sessionID  uuid.UUID
	observerID uint64
	view       glue.SessionView
}

type sessionEventMsg struct {
	sessionID  uuid.UUID
	observerID uint64
	event      contracts.EventStream
}

type sessionJoinDoneMsg struct {
	sessionID  uuid.UUID
	observerID uint64
	err        error
}

type messageSentMsg struct {
	clientMessageID string
	ownsWork        bool
	err             error
}
type turnCanceledMsg struct{ err error }

type clipboardImageMsg struct {
	image contracts.ImageInput
	err   error
}

type editorDoneMsg struct {
	text string
	err  error
}

type workspaceFilesChunkMsg struct {
	cwd   string
	files []string
	done  bool
}

type fileMatchesMsg struct {
	gen     uint64
	matches []string
}

type mcpPromptRenderedMsg struct {
	text string
	err  error
}

type sessionLoadedMsg struct {
	output          *glue.SessionOutput
	parentName      string
	parentAgentKind contracts.AgentKind
	records         []store.Record
	err             error
}
type sessionsListedMsg struct {
	sessions []contracts.SessionSummary
	err      error
}
type sessionIdentitiesMsg struct {
	sessions []contracts.SessionIdentity
	err      error
}
type providersListedMsg struct {
	providers []glue.ListModelOutput
	switching bool
	err       error
}
type sessionCreatedMsg struct {
	output *glue.SessionOutput
	err    error
}
type modelSetMsg struct {
	output *glue.SessionOutput
	err    error
}
type policySetMsg struct {
	output *glue.SessionOutput
	err    error
}
type compactedMsg struct {
	meta    *store.SessionMeta
	records []store.Record
	err     error
}
type timelineLoadedMsg struct {
	view *TimelineView
	err  error
}
type branchSelectedMsg struct {
	event     TimelineEvent
	checklist contracts.TaskChecklistState
	err       error
}
type approvalResolvedMsg struct{ err error }
type elicitResolvedMsg struct{ err error }
type renamedMsg struct {
	meta *store.SessionMeta
	err  error
}
type animationTickMsg struct{}
type policyFlashMsg struct{ id uint64 }
type cancelArmTimeoutMsg struct{ id uint64 }

const cancelArmTimeout = 10 * time.Second

func runChatTUI(ctx context.Context, client Client, sessions []contracts.SessionSummary, opts RunOptions, in io.Reader, out io.Writer) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	model := newChatModel(runCtx, client, sessions, opts)
	if needsPersona(runCtx, client) {
		model.showPersonaPage()
	}
	_, err := tea.NewProgram(model,
		tea.WithContext(runCtx),
		tea.WithInput(in),
		tea.WithOutput(out),
	).Run()
	return err
}

func newChatModel(ctx context.Context, client Client, sessions []contracts.SessionSummary, opts RunOptions) *chatModel {
	input := textarea.New()
	input.Placeholder = "Ask, plan, build... (external editor ctrl+x)"
	input.ShowLineNumbers = false
	input.DynamicHeight = true
	input.MinHeight = 1
	input.MaxHeight = 8
	input.MaxContentHeight = 200
	input.KeyMap.InsertNewline.SetKeys("shift+enter", "alt+enter", "ctrl+j")
	input.SetVirtualCursor(true)
	// The frame already says the composer is live, so it carries no marker: the
	// placeholder names what goes in.
	input.SetPromptFunc(0, func(textarea.PromptInfo) string { return "" })
	styleTextarea(&input, false)

	// The viewport only renders the window it is handed: the model owns the
	// scroll position, soft wrapping is done per block before it gets there,
	// and the wheel is handled with the rest of the transcript input.
	view := viewport.New()
	view.SoftWrap = false
	view.FillHeight = true
	view.Style = lipgloss.NewStyle().Padding(0, 1)

	m := &chatModel{
		ctx:            ctx,
		client:         client,
		styles:         newHarnessStyles(),
		viewport:       view,
		composer:       input,
		clipboard:      defaultClipboard(),
		scanFiles:      walkWorkspaceFiles,
		turnTextBlock:  -1,
		toolCallBlocks: make(map[string]int),
		skillNames:     make(map[string]string),
		pendingSends:   ds.NewSet[string](),
	}
	if opts.SessionID != uuid.Nil {
		m.modal = loadingModal("Opening session", "the session, its transcripts, its MCP servers and the model it runs on")
		m.initCmd = loadSessionCmd(ctx, client, opts.SessionID)
	} else {
		m.showSessions(sessions, true)
	}
	m.refreshComposerState()
	return m
}

// transcriptScrollStep is how far a wheel notch or ctrl+up/down moves the
// transcript, in lines. It matches what the viewport used to scroll by.
const transcriptScrollStep = 3

// refreshComposerState updates what the composer is for: whether it can take
// input at all, and the placeholder that says so. A composer that cannot take
// input keeps its draft, but its frame is grey instead of green.
func (m *chatModel) refreshComposerState() {
	waiting := !m.approvalReason && (m.approval != nil || isReadOnlyAgent(m.session.AgentKind))
	placeholder := "Ask, plan, build... (external editor ctrl+x)"
	if isReadOnlyAgent(m.session.AgentKind) {
		placeholder = "Read-only agent · Ctrl+O to open sessions"
	}
	switch {
	case m.approvalReason:
		placeholder = "(reason to deny · ⏎ send · esc cancel)"
	case m.approval != nil:
		placeholder = "answer the decision above to continue"
	}
	if waiting != m.composerWaiting {
		m.composerWaiting = waiting
		styleTextarea(&m.composer, waiting)
	}
	m.composer.Placeholder = placeholder
}

func (m *chatModel) Init() tea.Cmd {
	return tea.Batch(m.composer.Focus(), m.initCmd)
}

// contextUsed is the token count the context window should be measured
// against. This client's live report wins; otherwise the turn the session
// saved stands in, so a resumed session shows the context it actually holds
// instead of an empty window. It is the same rule the stats page applies.
func (m *chatModel) contextUsed() uint64 {
	if m.used > 0 {
		return m.used
	}
	if last := m.session.LastTurnMeta; last != nil {
		return last.Usage.ContextWindowTokens()
	}
	return 0
}

// contextWindowSize is the window that measurement is measured against, with
// the same fallback: a session that reports its window only from the saved turn
// still draws the right denominator before its model reports one.
func (m *chatModel) contextWindowSize() uint64 {
	if m.contextWindow > 0 {
		return m.contextWindow
	}
	if last := m.session.LastTurnMeta; last != nil {
		return last.ContextWindow
	}
	return 0
}

// sessionStats snapshots what the stats page draws. The last turn is the report
// this client saw live, otherwise the one the session saved, so a resumed
// session still shows the turn that filled its context. Context usage comes
// from the same reports: the live total when this client has one, and the turn
// that was measured when it does not.
func (m *chatModel) sessionStats() sessionStats {
	stats := sessionStats{
		meta:          m.session,
		status:        m.status,
		contextWindow: m.contextWindowSize(),
		used:          m.contextUsed(),
		tools:         m.availableTools,
		skills:        m.availableSkills,
		mcpPrompts:    m.mcpPrompts,
		mcpResources:  m.mcpResources,
		mcpStatus:     m.mcpStatus,
		checklist:     m.checklist,
		relativeErr:   m.relativeIdentityErr,
		projectErr:    m.projectErr,
	}
	if m.project.ID == m.session.ProjectID {
		stats.projectName = m.project.Name
	}
	last := m.session.LastTurnMeta
	switch {
	case m.lastUsage != nil:
		stats.usage = m.lastUsage
		stats.usageProvider, stats.usageModel = m.session.Provider, m.session.Model
	case last != nil:
		usage := last.Usage
		stats.usage = &usage
		stats.usageProvider, stats.usageModel = last.Provider, last.Model
	}
	if m.session.ParentID != uuid.Nil {
		parent := m.relativeFor(m.session.ParentID, nil)
		// Loading the session already named its caller, which is all there is
		// to go on when the engine's list has not answered yet.
		if parent.name == "" {
			parent.name, parent.kind = m.parentName, m.parentAgentKind
		}
		stats.parent = &parent
	}
	seen := make(map[uuid.UUID]struct{}, len(m.session.Offsprings)+len(m.sidecars))
	for _, id := range m.session.Offsprings {
		seen[id] = struct{}{}
		stats.children = append(stats.children, m.relativeFor(id, m.liveSidecar(id)))
	}
	// A child spawned after this client loaded the session is not in the
	// session's own list yet, so the reports carrying it are the only record.
	for i := range m.sidecars {
		if _, ok := seen[m.sidecars[i].ID]; ok {
			continue
		}
		stats.children = append(stats.children, m.relativeFor(m.sidecars[i].ID, &m.sidecars[i]))
	}
	return stats
}

// relativeFor names one session this one hangs off or owns. A session this
// client never opened is named by the identity the engine answered with; a live
// report always wins where it says something, because the answer was read
// earlier.
func (m *chatModel) relativeFor(id uuid.UUID, live *contracts.ChildStatus) statsRelative {
	relative := statsRelative{id: id}
	if identity, ok := m.relativeIdentities[id]; ok {
		relative.name, relative.kind, relative.status = identity.Name, identity.AgentKind, identity.Status
		relative.reported = true
	}
	if live != nil {
		relative.reported = true
		if live.Name != "" {
			relative.name = live.Name
		}
		if live.AgentKind != "" {
			relative.kind = live.AgentKind
		}
		if live.Status != "" {
			relative.status = live.Status
		}
	}
	return relative
}

// liveSidecar is the latest report from a session this one delegated to, which
// carries the status the index cannot know yet.
func (m *chatModel) liveSidecar(id uuid.UUID) *contracts.ChildStatus {
	for i := range m.sidecars {
		if m.sidecars[i].ID == id {
			return &m.sidecars[i]
		}
	}
	return nil
}

// statsRelativeIDs is every session the stats page will name: the session's
// caller, its children, and the children that have reported themselves since it
// loaded. The engine is asked about these and nothing else.
func (m *chatModel) statsRelativeIDs() []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(m.session.Offsprings)+len(m.sidecars)+1)
	seen := make(map[uuid.UUID]struct{}, cap(ids))
	add := func(id uuid.UUID) {
		if id == uuid.Nil {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	add(m.session.ParentID)
	for _, id := range m.session.Offsprings {
		add(id)
	}
	for i := range m.sidecars {
		add(m.sidecars[i].ID)
	}
	return ids
}

// recordIdentities folds the engine's answer into what the page draws. An id the
// engine did not answer for keeps whatever it was last called.
func (m *chatModel) recordIdentities(identities []contracts.SessionIdentity) {
	if m.relativeIdentities == nil {
		m.relativeIdentities = make(map[uuid.UUID]contracts.SessionIdentity, len(identities))
	}
	for _, identity := range identities {
		m.relativeIdentities[identity.ID] = identity
	}
}

// statsHintView is the row's hint that the session has a page of its own: the
// key to press, in the terminal's bright black.
func (m *chatModel) statsHintView() string {
	if m.session.ID == uuid.Nil {
		return ""
	}
	return m.styles.hint.Render("ctrl+d stats")
}

func (m *chatModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		// A resize reflows the blocks around the anchor, so a reader stays on
		// the block they were reading; only a view that was already at the
		// newest output follows it.
		m.reflow()
		return m, nil
	case sessionViewMsg:
		if m.sessionCancel == nil || msg.sessionID != m.session.ID || msg.observerID != m.sessionObserverID {
			return m, nil
		}
		m.used = 0
		// The view carries the session's own report, and the observer stream is
		// about to deliver the turns that follow it, so a report this client saw
		// in a session it has just left must not stand in for either.
		m.lastUsage = nil
		m.workStatus = ""
		m.workBegan = time.Time{}
		m.status = contracts.SessionIdle
		m.working = false
		m.toolCallBlocks = make(map[string]int)
		m.skillNames = make(map[string]string)
		m.applySessionView(msg.view)
		// A reader holding a drag keeps their place: the view is the session's
		// own history, not news, and following it would slide the text out from
		// under the pointer mid-selection.
		m.refreshTranscript(!m.selecting)
		m.reflow()
		return m, tea.Batch(waitStream(m.ctx, m.sessionStream), m.learningCountdownCmd())
	case sessionEventMsg:
		if m.sessionCancel == nil || msg.sessionID != m.session.ID || msg.observerID != m.sessionObserverID {
			return m, nil
		}
		// Live output follows the newest line only for a reader who is already
		// there. Reading back through the transcript while a turn runs is what
		// scrolling is for, so an event must not pull the view down from under
		// them. Asked before the event lands: an event that adds a line moves
		// the newest line, and afterwards the answer describes the transcript
		// as it stands rather than the view the reader left.
		follow := m.atBottom()
		// Every event draws as it arrives. A refresh costs one block render
		// rather than the whole message, because the block in flight is cached
		// like every other one.
		eventCmd := m.applySessionEvent(msg.event)
		m.refreshTranscript(follow)
		m.reflow()
		if msg.event.Kind == contracts.EventSubscriberGap {
			return m, m.startSessionObserver(msg.sessionID)
		}
		cmd := waitStream(m.ctx, m.sessionStream)
		if msg.event.Kind == contracts.EventApprovalRequested {
			cmd = tea.Batch(cmd, m.learningCountdownCmd())
		}
		if eventCmd != nil {
			cmd = tea.Batch(cmd, eventCmd)
		}
		return m, cmd
	case sessionJoinDoneMsg:
		if m.sessionCancel != nil && msg.sessionID == m.session.ID && msg.observerID == m.sessionObserverID && msg.err != nil && !errors.Is(msg.err, context.Canceled) {
			m.appendError(msg.err)
			m.refreshTranscript(true)
		}
		return m, nil
	case messageSentMsg:
		if msg.err != nil {
			// A prompt the session refused will never be taken from its inbox,
			// so the row it drew is retired here.
			m.pendingSends.Remove(msg.clientMessageID)
			// Only a send that opened the turn may close it; a refused queued
			// prompt leaves the running turn's status alone.
			if msg.ownsWork {
				m.status = contracts.SessionIdle
				m.working = false
				m.workStatus = ""
			}
			m.appendError(msg.err)
			m.refreshTranscript(true)
			m.reflow()
			if msg.ownsWork && m.session.ID != uuid.Nil {
				return m, m.startSessionObserver(m.session.ID)
			}
		}
		return m, nil
	case turnCanceledMsg:
		// A cancel the server refused leaves the turn as it was; clearing the
		// label lets the status view fall back to working until the session
		// reports its own status again.
		if msg.err != nil {
			m.workStatus = ""
			m.appendError(msg.err)
			m.refreshTranscript(true)
		}
		return m, nil
	case clipboardImageMsg:
		return m.handleClipboardImage(msg)
	case editorDoneMsg:
		if msg.err != nil {
			m.appendError(fmt.Errorf("open editor: %w", msg.err))
			m.refreshTranscript(true)
			m.reflow()
			return m, nil
		}
		m.composer.SetValue(msg.text)
		m.composer.CursorEnd()
		m.updateCommandMenu()
		m.reflow()
		return m, nil
	case workspaceFilesChunkMsg:
		// A listing for a workspace this session no longer has, or one the
		// picker stopped waiting for, is dropped. Its walk is cancelled by
		// closeFilePicker, and the walk's own emit check ends the stream.
		if msg.cwd != m.session.Cwd || m.filePicker == nil {
			return m, nil
		}
		if msg.done {
			if m.filesScan == msg.cwd {
				m.filesScan = ""
			}
			m.filesCancel, m.filesStream = nil, nil
			return m, nil
		}
		m.files = append(m.files, msg.files...)
		var next tea.Cmd
		if m.filesStream != nil {
			next = waitWorkspaceFiles(msg.cwd, m.filesStream)
		}
		// An empty query only shows the head, which the first batch already
		// decided; a typed query is re-run over the growing listing.
		if m.filePicker.query != "" || len(m.filePicker.matches) == 0 {
			next = tea.Batch(next, m.requestMatch(m.filePicker.query))
		}
		return m, next
	case fileMatchesMsg:
		m.matchRunning = false
		if m.filePicker != nil && msg.gen == m.matchGen {
			m.filePicker.matches = msg.matches
			m.filePicker.selected = min(m.filePicker.selected, max(len(msg.matches)-1, 0))
			m.reflow()
		}
		if m.matchDirty && m.filePicker != nil {
			m.matchDirty = false
			return m, m.requestMatch(m.filePicker.query)
		}
		m.matchDirty = false
		return m, nil
	case mcpPromptRenderedMsg:
		// The form put up a loading modal on submit; dismiss it on both the
		// success and the error path.
		m.modal = nil
		if msg.err != nil {
			m.appendError(msg.err)
			m.refreshTranscript(true)
			m.reflow()
			return m, nil
		}
		m.composer.SetValue(msg.text)
		m.composer.CursorEnd()
		m.updateCommandMenu()
		m.reflow()
		return m, nil
	case sessionLoadedMsg:
		if msg.err != nil {
			m.showNotice("Could not open session", msg.err.Error(), true)
			return m, nil
		}
		m.session = msg.output.SessionMeta
		m.parentName = msg.parentName
		m.parentAgentKind = msg.parentAgentKind
		m.relatedSessionSelection = uuid.Nil
		m.used = 0
		m.lastUsage = nil
		m.workStatus = ""
		m.workBegan = time.Time{}
		m.working = false
		m.cancelArmed = false
		m.cancelStatus = ""
		m.status = contracts.SessionIdle
		m.contextWindow = msg.output.ContextWindow
		m.thinking = msg.output.Thinking
		m.availableThinking = msg.output.AvailableThinking
		m.activePolicy = msg.output.ActivePolicy
		m.availablePolicies = msg.output.AvailablePolicies
		m.modalities = msg.output.InputModalities
		m.availableTools = msg.output.Tools
		m.availableSkills = msg.output.Skills
		m.mcpStatus = msg.output.MCP
		m.pending = nil
		m.approval = nil
		m.approvalChoice = 0
		m.approvalReason = false
		m.approvalShown = false
		m.approvalDraft = ""
		m.stopStreaming()
		m.commandMenu = false
		m.closeFilePicker()
		m.toolCallBlocks = make(map[string]int)
		m.skillNames = make(map[string]string)
		m.pendingSends = ds.NewSet[string]()
		m.client.SetSession(msg.output.ID)
		m.replaceBlocks(blocksFromRecords(msg.records))
		m.setChecklist(taskChecklistFromRecords(msg.records))
		m.modal = nil
		m.reflow()
		m.refreshTranscript(true)
		return m, m.startSessionObserver(msg.output.ID)
	case personaSavedMsg:
		if m.modal == nil || m.modal.kind != modalPersona {
			return m, nil
		}
		if msg.err != nil {
			m.modal.errText = "could not save: " + msg.err.Error()
			return m, nil
		}
		return m, m.finishPersonaPage()
	case sessionsListedMsg:
		if msg.err != nil {
			m.showNotice("Could not list sessions", msg.err.Error(), false)
		} else {
			m.showSessions(msg.sessions, false)
		}
		return m, nil
	case sessionIdentitiesMsg:
		// The page draws what it is given and re-reads it every frame, so a
		// failure leaves the sessions it could not name as bare ids, and says so
		// rather than hiding that they were never named.
		m.relativeIdentityErr = msg.err
		if msg.err == nil {
			m.recordIdentities(msg.sessions)
		}
		return m, nil
	case projectMsg:
		m.project, m.projectErr = msg.project, msg.err
		return m, nil
	case sessionActionedMsg:
		if msg.err != nil {
			m.showNotice("Could not "+msg.action+" session", msg.err.Error(), false)
			return m, nil
		}
		m.applySessionAction(msg)
		if msg.action == "delete" && m.modal != nil && m.modal.kind == modalSessions {
			return m, listSessionsCmd(m.ctx, m.client)
		}
		return m, nil
	case projectsListedMsg:
		if msg.err != nil {
			m.showNotice("Could not list projects", msg.err.Error(), false)
		} else {
			m.showNewSessionPage(msg.choices)
		}
		return m, nil
	case providersListedMsg:
		if msg.err != nil {
			m.showNotice("Could not list models", msg.err.Error(), false)
		} else {
			m.showModels(msg.providers, msg.switching)
		}
		return m, nil
	case artifactSavedMsg:
		if msg.err != nil {
			m.showNotice("Could not save the generated image", msg.err.Error(), false)
			return m, nil
		}
		m.blocks = append(m.blocks, block{role: "event", text: "saved " + m.relativePaths(msg.paths)})
		m.refreshTranscript(true)
		return m, nil
	case reportSavedMsg:
		if msg.err != nil {
			m.showNotice("Could not save the report", msg.err.Error(), false)
			return m, nil
		}
		m.blocks = append(m.blocks, block{role: "event", text: "saved " + m.relativePaths([]string{msg.path})})
		m.refreshTranscript(true)
		return m, nil
	case sessionCreatedMsg:
		if msg.err != nil {
			m.showNotice("Could not create session", msg.err.Error(), false)
			return m, nil
		}
		m.session = msg.output.SessionMeta
		m.parentName = ""
		m.parentAgentKind = ""
		m.relatedSessionSelection = uuid.Nil
		m.workStatus = ""
		m.workBegan = time.Time{}
		m.working = false
		m.cancelArmed = false
		m.cancelStatus = ""
		m.status = contracts.SessionIdle
		m.approval = nil
		m.approvalChoice = 0
		m.approvalReason = false
		m.approvalShown = false
		m.approvalDraft = ""
		m.stopStreaming()
		m.commandMenu = false
		m.closeFilePicker()
		m.toolCallBlocks = make(map[string]int)
		m.skillNames = make(map[string]string)
		m.pendingSends = ds.NewSet[string]()
		m.contextWindow = msg.output.ContextWindow
		m.thinking = msg.output.Thinking
		m.availableThinking = msg.output.AvailableThinking
		m.activePolicy = msg.output.ActivePolicy
		m.availablePolicies = msg.output.AvailablePolicies
		m.modalities = msg.output.InputModalities
		m.availableTools = msg.output.Tools
		m.availableSkills = msg.output.Skills
		m.mcpStatus = msg.output.MCP
		m.pending = nil
		m.client.SetSession(msg.output.ID)
		m.replaceBlocks(nil)
		m.setChecklist(contracts.TaskChecklistState{})
		m.used = 0
		m.lastUsage = nil
		m.modal = nil
		// The response carries the MCP status because this client has not joined
		// the new session yet; the join view repeats it once it arrives, which
		// costs one idempotent notice.
		m.noticeMCPStatus(msg.output.MCP)
		m.reflow()
		m.refreshTranscript(true)
		return m, m.startSessionObserver(msg.output.ID)
	case modelSetMsg:
		if msg.err != nil {
			m.appendError(msg.err)
		} else {
			m.session = msg.output.SessionMeta
			m.contextWindow = msg.output.ContextWindow
			m.thinking = msg.output.Thinking
			m.availableThinking = msg.output.AvailableThinking
			m.activePolicy = msg.output.ActivePolicy
			m.availablePolicies = msg.output.AvailablePolicies
			m.modalities = msg.output.InputModalities
			m.availableTools = msg.output.Tools
			m.availableSkills = msg.output.Skills
			m.mcpStatus = msg.output.MCP
			m.pending = nil
			m.reflow()
			m.blocks = append(m.blocks, block{role: "event", text: "Model switched to " + msg.output.Model + " @ " + msg.output.Provider})
		}
		m.modal = nil
		m.refreshTranscript(true)
		return m, nil
	case policySetMsg:
		var flash tea.Cmd
		if msg.err != nil {
			m.appendError(msg.err)
		} else {
			// The session event may arrive before this response. Whichever gets
			// here first records the change; the other only refreshes the list.
			changed := msg.output.ActivePolicy != m.activePolicy
			m.activePolicy = msg.output.ActivePolicy
			m.availablePolicies = msg.output.AvailablePolicies
			if changed {
				m.blocks = append(m.blocks, block{role: "event", text: "Tool policy: " + msg.output.ActivePolicy})
				flash = m.flashPolicy()
			}
		}
		// A custom policy adds its name inside the frame, so the composer's
		// height may change and the layout has to follow it.
		m.reflow()
		m.refreshTranscript(true)
		return m, flash
	case policyFlashMsg:
		if msg.id == m.policyFlashID {
			m.policyFlash = false
		}
		return m, nil
	case compactedMsg:
		m.working = false
		if msg.err != nil {
			m.appendError(msg.err)
		} else {
			m.session = *msg.meta
			m.used = 0
			// The measurement describes the context compaction has just
			// replaced, so it goes with it: the next turn measures the new one
			// and both this page and the status row read that.
			m.lastUsage = nil
			m.session.LastTurnMeta = nil
			m.replaceBlocks(blocksFromRecords(msg.records))
			m.setChecklist(taskChecklistFromRecords(msg.records))
		}
		m.refreshTranscript(true)
		return m, nil
	case timelineLoadedMsg:
		if msg.err != nil {
			m.showNotice("Could not load timeline", msg.err.Error(), false)
		} else {
			m.showTimeline(msg.view)
		}
		return m, nil
	case branchSelectedMsg:
		if msg.err != nil {
			m.appendError(msg.err)
		} else {
			m.setChecklist(msg.checklist)
			m.blocks = append(m.blocks, block{role: "event", text: branchSelectionLabel(msg.event)})
		}
		m.modal = nil
		m.refreshTranscript(true)
		return m, nil
	case approvalResolvedMsg:
		if msg.err != nil {
			if m.approval != nil {
				m.approval.holdSent = false
			}
			m.appendError(msg.err)
			m.refreshTranscript(true)
		}
		return m, nil
	case elicitResolvedMsg:
		// The form closed on submit, so a refusal has nowhere else to surface:
		// it lands in the transcript and reflows like any other error.
		if msg.err != nil {
			m.appendError(msg.err)
			m.refreshTranscript(true)
			m.reflow()
		}
		return m, nil
	case renamedMsg:
		if msg.err != nil {
			m.appendError(msg.err)
		} else if msg.meta != nil {
			m.session.Name = msg.meta.Name
			m.blocks = append(m.blocks, block{role: "event", text: "Session renamed to " + msg.meta.Name})
		}
		m.refreshTranscript(true)
		return m, nil
	case learningCountdownMsg:
		return m, m.learningCountdownCmd()
	case animationTickMsg:
		if m.working {
			return m, animationTickCmd()
		}
		return m, nil
	case cancelArmTimeoutMsg:
		if m.cancelArmed && msg.id == m.cancelArmID {
			m.cancelArmed = false
			m.workStatus = m.cancelStatus
			m.cancelStatus = ""
			m.reflow()
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.PasteMsg:
		if m.modal == nil && isLearningApproval(m.approval) {
			if !m.guidanceOpen() {
				return m, nil
			}
			cmd := m.guidance.update(msg)
			m.reflow()
			return m, cmd
		}
		if m.modal == nil && (m.approvalReason || !isReadOnlyAgent(m.session.AgentKind)) {
			var cmd tea.Cmd
			m.composer, cmd = m.composer.Update(msg)
			m.updateCommandMenu()
			m.reflow()
			return m, cmd
		}
		return m, nil
	case tea.MouseMsg:
		if m.modal == nil {
			return m.handleMouse(msg)
		}
		return m, nil
	case clipboardCopyMsg:
		return m.handleCopied(msg)
	case dragScrollTickMsg:
		return m, m.dragScrollStep()
	}

	if m.modal == nil {
		var composerCmd tea.Cmd
		m.composer, composerCmd = m.composer.Update(message)
		if m.guidanceOpen() {
			composerCmd = tea.Batch(composerCmd, m.guidance.update(message))
		}
		m.reflow()
		return m, composerCmd
	}
	return m, nil
}

func (m *chatModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	if key == "ctrl+o" && m.modal == nil {
		m.openSessionList()
		return m, listSessionsCmd(m.ctx, m.client)
	}
	// The session's own accounting is a page like any other, and the key that
	// opens it closes it again. The sessions this one hangs off and owns are
	// asked about here, so the page can name them by more than an id.
	if key == "ctrl+d" && m.modal == nil {
		if m.session.ID == uuid.Nil {
			return m, nil
		}
		m.modal = &modalModel{
			kind: modalStats, title: "Session stats",
			body:  "What this session is, how full its context is, and where the last turn's tokens went.",
			stats: m.sessionStats(),
		}
		return m, tea.Batch(sessionIdentitiesCmd(m.ctx, m.client, m.statsRelativeIDs()), projectCmd(m.ctx, m.client, m.session.ProjectID))
	}
	if key == "esc" && m.modal == nil && m.relatedSessionSelection != uuid.Nil {
		m.relatedSessionSelection = uuid.Nil
		return m, nil
	}
	// Relationship navigation stays available even while HITL owns the rest of
	// the keyboard. Menus with their own arrow navigation retain precedence.
	if m.modal == nil && !m.guidanceOpen() && !m.commandMenu && m.filePicker == nil && m.resourcePicker == nil &&
		(strings.TrimSpace(m.composer.Value()) == "" || (m.approval != nil && !m.approvalReason)) {
		switch key {
		case "up":
			if m.moveRelatedSessionSelection(-1) {
				return m, nil
			}
		case "down":
			if m.moveRelatedSessionSelection(1) {
				return m, nil
			}
		case "enter":
			if m.relatedSessionSelection != uuid.Nil {
				return m, m.openRelatedSession(m.relatedSessionSelection)
			}
		}
	}
	if m.modal != nil {
		return m, m.handleModalKey(msg)
	}
	// A pending decision owns the keyboard: the turn is blocked until it is
	// answered, so the composer is not accepting prompts anyway.
	if m.guidanceOpen() {
		if cmd, handled := m.handleGuidanceKey(msg); handled {
			return m, cmd
		}
	}
	if model, cmd, handled := m.handleApprovalKey(key); handled {
		return model, cmd
	}
	if key == "shift+tab" && m.session.ID != uuid.Nil {
		return m, m.cyclePolicy()
	}
	if m.working && key == "esc" && !isReadOnlyAgent(m.session.AgentKind) {
		if !m.cancelArmed {
			m.cancelArmed = true
			m.cancelArmID++
			m.cancelStatus = m.workStatus
			m.workStatus = "press esc again to cancel"
			m.reflow()
			return m, cancelArmTimeoutCmd(m.cancelArmID)
		} else {
			m.cancelArmed = false
			m.cancelStatus = ""
			m.workStatus = "canceling"
			m.reflow()
			return m, cancelTurnCmd(m.ctx, m.client, m.session.ID)
		}
	}
	switch msg.Key().Keystroke() {
	case "ctrl+x":
		if isReadOnlyAgent(m.session.AgentKind) {
			return m, nil
		}
		return m, editComposerCmd(m.composer.Value())
	case "ctrl+v":
		if isReadOnlyAgent(m.session.AgentKind) {
			return m, nil
		}
		return m, m.pasteImage()
	case "ctrl+u":
		// Clear staged images and the composer text; with none staged, ctrl+u
		// keeps its normal delete-before-cursor behavior.
		if len(m.pending) > 0 {
			m.composer.Reset()
			m.clearAttachments()
			return m, nil
		}
	}
	if m.working {
		// A running turn does not stop the composer: a prompt typed now is
		// queued by the session and served next. The model picker stays closed
		// while that turn runs.
		if !isReadOnlyAgent(m.session.AgentKind) && key == "ctrl+m" {
			return m, nil
		}
	}
	if key == "ctrl+m" {
		if isReadOnlyAgent(m.session.AgentKind) {
			return m, nil
		}
		m.modal = loadingModal("Loading models", "the model providers and the models they offer")
		return m, listProvidersCmd(m.ctx, m.client, true)
	}
	if key == "ctrl+t" {
		if isReadOnlyAgent(m.session.AgentKind) {
			return m, nil
		}
		m.cycleThinking()
		return m, nil
	}
	if m.commandMenu {
		matches := matchingCommands(m.composer.Value(), m.mcpPrompts, m.availableSkills)
		switch key {
		case "esc":
			m.commandMenu = false
			m.reflow()
			return m, nil
		case "up":
			m.commandSelection = (m.commandSelection - 1 + len(matches)) % len(matches)
			return m, nil
		case "down":
			m.commandSelection = (m.commandSelection + 1) % len(matches)
			return m, nil
		case "tab":
			m.commandMenu = false
			if prompt, ok := m.promptFor(matches[m.commandSelection].name); ok && promptArgsNeeded(prompt, nil) {
				if m.session.ID == uuid.Nil {
					m.appendError(errors.New("no active session"))
					m.refreshTranscript(true)
					m.reflow()
					return m, nil
				}
				return m, m.openPromptArgsForm(prompt, nil)
			}
			m.composer.SetValue(matches[m.commandSelection].insertion())
			m.reflow()
			return m, nil
		case "enter":
			for _, command := range matches {
				if command.name == m.composer.Value() {
					m.commandMenu = false
					return m, m.submit()
				}
			}
			m.commandMenu = false
			if prompt, ok := m.promptFor(matches[m.commandSelection].name); ok && promptArgsNeeded(prompt, nil) {
				if m.session.ID == uuid.Nil {
					m.appendError(errors.New("no active session"))
					m.refreshTranscript(true)
					m.reflow()
					return m, nil
				}
				return m, m.openPromptArgsForm(prompt, nil)
			}
			m.composer.SetValue(matches[m.commandSelection].insertion())
			m.reflow()
			return m, nil
		}
	}
	// Scrolling owns the transcript, so the layout does not have to run again:
	// scrollTranscript already placed the window.
	if key == "pgup" {
		m.scrollTranscript(-m.transcriptHeight())
		return m, nil
	}
	if key == "pgdown" {
		m.scrollTranscript(m.transcriptHeight())
		return m, nil
	}
	if key == "ctrl+up" {
		m.scrollTranscript(-transcriptScrollStep)
		return m, nil
	}
	if key == "ctrl+down" {
		m.scrollTranscript(transcriptScrollStep)
		return m, nil
	}
	if isReadOnlyAgent(m.session.AgentKind) && !m.approvalReason {
		return m, nil
	}
	if key == "enter" {
		if m.filePicker != nil {
			if len(m.filePicker.matches) > 0 {
				path := m.filePicker.matches[m.filePicker.selected]
				value := m.composer.Value()
				m.composer.SetValue(value[:m.filePicker.start] + "@" + path + value[m.filePicker.start+1+len(m.filePicker.query):])
				m.composer.CursorEnd()
			}
			m.closeFilePicker()
			m.reflow()
			return m, nil
		}
		if m.resourcePicker != nil {
			if len(m.resourcePicker.matches) > 0 {
				resource := m.resourcePicker.matches[m.resourcePicker.selected]
				value := m.composer.Value()
				m.composer.SetValue(value[:m.resourcePicker.start] + "#" + resource.URI + value[m.resourcePicker.start+1+len(m.resourcePicker.query):])
				m.composer.CursorEnd()
			}
			m.resourcePicker = nil
			m.reflow()
			return m, nil
		}
		return m, m.submit()
	}

	if m.filePicker != nil {
		switch key {
		case "esc":
			m.closeFilePicker()
			m.reflow()
			return m, nil
		case "up":
			m.filePicker.selected = (m.filePicker.selected - 1 + max(len(m.filePicker.matches), 1)) % max(len(m.filePicker.matches), 1)
			return m, nil
		case "down", "tab":
			m.filePicker.selected = (m.filePicker.selected + 1) % max(len(m.filePicker.matches), 1)
			return m, nil
		}
	}

	if m.resourcePicker != nil {
		switch key {
		case "esc":
			m.resourcePicker = nil
			m.reflow()
			return m, nil
		case "up":
			m.resourcePicker.selected = (m.resourcePicker.selected - 1 + max(len(m.resourcePicker.matches), 1)) % max(len(m.resourcePicker.matches), 1)
			return m, nil
		case "down", "tab":
			m.resourcePicker.selected = (m.resourcePicker.selected + 1) % max(len(m.resourcePicker.matches), 1)
			return m, nil
		}
	}

	var cmd, pickerCmd tea.Cmd
	before := m.composer.Value()
	m.composer, cmd = m.composer.Update(msg)
	value := m.composer.Value()
	if m.filePicker != nil {
		if len(value) < m.filePicker.start || !strings.HasPrefix(value[m.filePicker.start:], "@") || strings.ContainsAny(value[m.filePicker.start+1:], " \t\n") {
			m.closeFilePicker()
		} else {
			pickerCmd = m.requestMatch(value[m.filePicker.start+1:])
		}
	} else if value == before+"@" && m.session.Cwd != "" {
		// The picker opens empty and fills as batches arrive; neither the walk
		// nor the match runs on this goroutine.
		m.filePicker = &filePicker{start: len(before)}
		pickerCmd = m.workspaceFilesCmd()
	}
	if m.resourcePicker != nil {
		if len(value) < m.resourcePicker.start || !strings.HasPrefix(value[m.resourcePicker.start:], "#") || strings.ContainsAny(value[m.resourcePicker.start+1:], " \t\n") {
			m.resourcePicker = nil
		} else {
			m.resourcePicker.filter(value[m.resourcePicker.start+1:])
		}
	} else if value == before+"#" && m.session.ID != uuid.Nil {
		if len(m.mcpResources) == 0 {
			m.showNotice("No MCP resources", "This session exposes no MCP resource to reference.", false)
		} else {
			m.resourcePicker = &resourcePicker{resources: m.mcpResources, start: len(before)}
			m.resourcePicker.filter("")
		}
	}
	m.updateCommandMenu()
	m.reflow()
	return m, tea.Batch(cmd, pickerCmd)
}

func (m *chatModel) cycleThinking() {
	if len(m.availableThinking) == 0 {
		m.showNotice("Thinking unavailable", "The current model does not support configurable thinking.", false)
		return
	}
	next := m.availableThinking[0]
	for i, pattern := range m.availableThinking {
		if pattern != m.thinking {
			continue
		}
		if i+1 < len(m.availableThinking) {
			next = m.availableThinking[i+1]
		}
		break
	}
	m.thinking = next
	m.reflow()
}

// cyclePolicy asks the engine to move to the next tool policy. The switch is
// the engine's decision to make, so the view updates from its answer rather
// than optimistically.
func (m *chatModel) cyclePolicy() tea.Cmd {
	if m.session.AgentKind == contracts.ExperienceLoopAgent {
		m.showNotice("Tool policy is fixed", "A learning loop always runs under its built-in policy.", false)
		return nil
	}
	if len(m.availablePolicies) == 0 {
		m.showNotice("Tool policy unavailable", "This session reports no tool policies.", false)
		return nil
	}
	next := m.availablePolicies[0]
	for i, name := range m.availablePolicies {
		if name != m.activePolicy {
			continue
		}
		if i+1 < len(m.availablePolicies) {
			next = m.availablePolicies[i+1]
		}
		break
	}
	if next == m.activePolicy {
		return nil
	}
	return setSessionPolicyCmd(m.ctx, m.client, next)
}

func (m *chatModel) handleSessionSearchKey(msg tea.KeyPressMsg, key string) (tea.Cmd, bool) {
	modal := m.modal
	if modal.sessionSearching {
		switch key {
		case "esc":
			modal.sessionQuery = ""
			modal.filterSessions()
			modal.sessionSearching = false
		case "enter":
			if len(modal.options) < 2 && modal.sessionQuery != "" {
				return nil, true
			}
			return m.activateModal(modal.selected), true
		case "backspace":
			if runes := []rune(modal.sessionQuery); len(runes) > 0 {
				modal.sessionQuery = string(runes[:len(runes)-1])
				modal.filterSessions()
			}
		case "up":
			modal.move(-1)
		case "down":
			modal.move(1)
		default:
			if text := msg.Key().Text; text != "" {
				modal.sessionQuery += text
				modal.filterSessions()
			}
		}
		return nil, true
	}
	if key == "/" {
		modal.sessionSearching = true
		modal.pendingDelete = uuid.Nil
		return nil, true
	}
	return nil, false
}

// handleSessionListKey routes the keys the session list owns: "d" deletes a
// saved session and "c" closes one the engine is holding. A delete is armed by
// the first "d" and confirmed by the second, and every other key drops the arm,
// so the confirmation cannot outlive the row it was meant for.
func (m *chatModel) handleSessionListKey(key string) (tea.Cmd, bool) {
	if len(m.modal.options) == 0 {
		return nil, false
	}
	selected := clamp(m.modal.selected, 0, len(m.modal.options)-1)
	option := m.modal.options[selected]
	// Every key drops an arm first; "d" puts it back. Nothing else can carry a
	// confirmation over to a later press.
	armed := m.modal.pendingDelete
	m.modal.pendingDelete = uuid.Nil

	switch key {
	case "d":
		if option.session == uuid.Nil {
			return nil, false
		}
		if isReadOnlyAgent(option.agentKind) && option.sessionActive {
			m.showNotice("Agent belongs to its caller", "Close the caller session before deleting its agent.", false)
			return nil, true
		}
		if armed == option.session {
			return deleteSessionCmd(m.ctx, m.client, option.session), true
		}
		m.modal.pendingDelete = option.session
		return nil, true
	case "c":
		if option.session == uuid.Nil {
			return nil, false
		}
		if isReadOnlyAgent(option.agentKind) {
			m.showNotice("Agent belongs to its caller", "Close the caller session to stop its agents.", false)
			return nil, true
		}
		if !option.sessionActive {
			// The engine has nothing to tear down: the session is saved history,
			// already closed. Say so here rather than spend a round trip on it.
			m.showNotice("Session is not open", "Only a session the engine is holding can be closed.", false)
			return nil, true
		}
		return closeSessionCmd(m.ctx, m.client, option.session), true
	case "esc":
		if armed != uuid.Nil {
			return nil, true
		}
	}
	return nil, false
}

// handlePromptArgsKey routes the prompt-argument form's keys. It owns the
// keyboard while the form is open, so the letters that navigate a list — j, k,
// h, l — land in the focused field instead.
func (m *chatModel) handlePromptArgsKey(msg tea.KeyPressMsg, key string) (tea.Cmd, bool) {
	fields := m.modal.promptFields
	if len(fields) == 0 {
		if key == "esc" {
			m.modal = nil
			m.reflow()
		}
		return nil, true
	}
	focus := clamp(m.modal.promptFocus, 0, len(fields)-1)
	m.modal.promptFocus = focus
	switch key {
	case "esc":
		m.modal = nil
		m.reflow()
		return nil, true
	case "enter":
		for _, field := range fields {
			if field.required && strings.TrimSpace(field.input.Value()) == "" {
				return nil, true
			}
		}
		return m.submitPromptArgs(), true
	case "tab", "down":
		m.focusPromptArg((focus + 1) % len(fields))
		return nil, true
	case "shift+tab", "up":
		m.focusPromptArg((focus - 1 + len(fields)) % len(fields))
		return nil, true
	}
	// Everything else belongs to the focused field: the textarea already owns
	// the caret, the selection and the editing keys, so j/k/h/l type instead of
	// navigating the form.
	var cmd tea.Cmd
	fields[focus].input, cmd = fields[focus].input.Update(msg)
	return cmd, true
}

// focusPromptArg moves the form's focus and re-lays the fields out, so the box
// holding the keyboard is the box the screen frames.
func (m *chatModel) focusPromptArg(index int) {
	m.modal.promptFocus = index
	m.modal.layoutPromptArgs(m.width)
}

// handleElicitKey routes the elicitation form's keys. It owns the keyboard while
// the form is open, so a letter that would navigate a list — j, k, h, l — lands
// in the focused field instead.
func (m *chatModel) handleElicitKey(msg tea.KeyPressMsg, key string) (tea.Cmd, bool) {
	fields := m.modal.elicitFields
	focus := -1
	if len(fields) > 0 {
		focus = clamp(m.modal.elicitFocus, 0, len(fields)-1)
		m.modal.elicitFocus = focus
	}
	switch key {
	case "esc":
		return m.submitElicit(contracts.ElicitationCancel, nil), true
	case "enter":
		if m.elicitEnterFlips(fields, focus) {
			fields[focus].boolValue = !fields[focus].boolValue
			return nil, true
		}
		content, reason := elicitContent(fields)
		if reason != "" {
			// The footer already names the problem; enter simply does nothing
			// until the rows can be accepted.
			return nil, true
		}
		return m.submitElicit(contracts.ElicitationAccept, content), true
	case "space":
		if focus >= 0 && fields[focus].elicitKind == elicitBoolean {
			fields[focus].boolValue = !fields[focus].boolValue
			return nil, true
		}
		// A text row needs the space itself, so it falls through to the field
		// below rather than being eaten here.
	case "tab", "down":
		if len(fields) > 0 {
			m.focusElicitField((focus + 1) % len(fields))
		}
		return nil, true
	case "shift+tab", "up":
		if len(fields) > 0 {
			m.focusElicitField((focus - 1 + len(fields)) % len(fields))
		}
		return nil, true
	}
	// Everything else belongs to the focused text field, so the textarea owns
	// the caret and the editing keys. A boolean row has nothing to type into,
	// so it swallows the key rather than let the list navigation behind the
	// form act on it.
	if focus < 0 || fields[focus].elicitKind == elicitBoolean {
		return nil, true
	}
	var cmd tea.Cmd
	fields[focus].input, cmd = fields[focus].input.Update(msg)
	return cmd, true
}

// focusElicitField moves the form's focus and re-lays the fields out, so the box
// holding the keyboard is the box the screen frames.
func (m *chatModel) focusElicitField(index int) {
	m.modal.elicitFocus = index
	m.modal.layoutElicitFields(m.width)
}

// elicitEnterFlips decides whether enter flips the focused row instead of
// submitting. A boolean row has no textarea to accept enter, so enter is its
// activation key — but only while some other row can still submit, so an
// all-boolean form keeps a way to accept rather than being stuck flipping.
func (m *chatModel) elicitEnterFlips(fields []promptField, focus int) bool {
	if focus < 0 || fields[focus].elicitKind != elicitBoolean {
		return false
	}
	for i, field := range fields {
		if i != focus && field.elicitKind != elicitBoolean {
			return true
		}
	}
	return false
}

// handleTimelineSearchKey routes the branch timeline's search keys: opening the
// prompt, typing a query, and cycling the hits it found. It reports whether it
// consumed the key, so the list's own navigation only sees the rest.
func (m *chatModel) handleTimelineSearchKey(msg tea.KeyPressMsg, key string) (tea.Cmd, bool) {
	modal := m.modal
	if modal.searching {
		switch key {
		case "esc":
			modal.searching = false
			modal.search("")
		case "enter":
			modal.searching = false
		case "backspace":
			if runes := []rune(modal.query); len(runes) > 0 {
				modal.search(string(runes[:len(runes)-1]))
			}
		default:
			if text := msg.Key().Text; text != "" {
				modal.search(modal.query + text)
			}
		}
		// A search in flight owns every key: the list must not move under a
		// query being typed.
		return nil, true
	}
	switch key {
	case "/":
		modal.search("")
		modal.searching = true
	case "n":
		modal.nextMatch(1)
	case "N":
		modal.nextMatch(-1)
	default:
		return nil, false
	}
	return nil, true
}

func (m *chatModel) handleModalKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if m.modal.kind == modalStats {
		if cmd, handled := m.handleStatsKey(key); handled {
			return cmd
		}
	}
	if m.modal.kind == modalSessions {
		if cmd, handled := m.handleSessionSearchKey(msg, key); handled {
			return cmd
		}
		if cmd, handled := m.handleSessionListKey(key); handled {
			return cmd
		}
	}
	if m.modal.kind == modalTimeline {
		if cmd, handled := m.handleTimelineSearchKey(msg, key); handled {
			return cmd
		}
	}
	if m.modal.kind == modalPromptArgs {
		if cmd, handled := m.handlePromptArgsKey(msg, key); handled {
			return cmd
		}
	}
	if m.modal.kind == modalNewSession {
		return m.handleNewSessionKey(msg, key)
	}
	if m.modal.kind == modalPersona {
		return m.handlePersonaKey(msg, key)
	}
	if m.modal.kind == modalElicit {
		if cmd, handled := m.handleElicitKey(msg, key); handled {
			return cmd
		}
	}
	switch key {
	case "up", "left", "k", "h":
		m.modal.move(-1)
	case "down", "right", "j", "l", "tab":
		m.modal.move(1)
	case "shift+tab":
		m.modal.move(-1)
	case "esc":
		if !m.modal.required {
			if m.modal.kind == modalSessions {
				return m.resumeSessionFromList()
			}
			return m.closePage()
		}
	case "enter":
		return m.activateModal(m.modal.selected)
	default:
		if msg.Key().Text != "" {
			runes := []rune(msg.Key().Text)
			if len(runes) == 1 {
				if index, ok := m.modal.optionForShortcut(runes[0]); ok {
					return m.activateModal(index)
				}
			}
		}
	}
	return nil
}

// handleStatsKey routes the keys the session-stats page owns: it scrolls the
// whole page, and the key that opened it takes it down again. The offset is
// bounded by the window the renderer last drew, so a scroll can never run away
// from what is on screen.
func (m *chatModel) handleStatsKey(key string) (tea.Cmd, bool) {
	switch key {
	case "up", "k":
		m.modal.scroll = m.clampStatsScroll(m.modal.scroll - 1)
	case "down", "j":
		m.modal.scroll = m.clampStatsScroll(m.modal.scroll + 1)
	case "pgup":
		m.modal.scroll = m.clampStatsScroll(m.modal.scroll - max(m.modal.rows, 1))
	case "pgdown":
		m.modal.scroll = m.clampStatsScroll(m.modal.scroll + max(m.modal.rows, 1))
	case "ctrl+d":
		return m.closePage(), true
	default:
		return nil, false
	}
	return nil, true
}

// clampStatsScroll keeps the page's offset inside what it has to show: the last
// window ends on the last line rather than scrolling past it.
func (m *chatModel) clampStatsScroll(offset int) int {
	total := len(m.modal.stats.lines(max(m.width-4, 1), m.styles))
	return clamp(offset, 0, max(total-m.modal.rows, 0))
}

func (m *chatModel) resumeSessionFromList() tea.Cmd {
	m.modal = nil
	m.reflow()
	if m.session.ID != uuid.Nil {
		return m.startSessionObserver(m.session.ID)
	}
	return nil
}

// closePage takes down a full page that owns nothing but itself. A page opened
// before the session was joined leaves no observer behind, so one is started
// again here.
func (m *chatModel) closePage() tea.Cmd {
	m.modal = nil
	m.reflow()
	if m.session.ID != uuid.Nil && m.sessionCancel == nil {
		return m.startSessionObserver(m.session.ID)
	}
	return nil
}

func (m *chatModel) activateModal(index int) tea.Cmd {
	if m.modal == nil || index < 0 || index >= len(m.modal.options) {
		return nil
	}
	modal, option := m.modal, m.modal.options[index]
	switch modal.kind {
	case modalSessions:
		if option.session == uuid.Nil {
			return m.startNewSession()
		}
		if option.session == m.session.ID {
			return m.resumeSessionFromList()
		}
		m.modal = loadingModal("Opening session", "the session, its transcripts, its MCP servers and the model it runs on")
		return loadSessionCmd(m.ctx, m.client, option.session)
	case modalModels:
		m.modal = loadingModal("Applying model", "the session's new model capacity")
		if modal.switching {
			return setModelCmd(m.ctx, m.client, option.provider, option.model)
		}
		opts := m.newSession
		opts.Provider, opts.Model = option.provider, option.model
		return createSessionCmd(m.ctx, m.client, opts)
	case modalCommands:
		m.modal = nil
	case modalTimeline:
		if option.event != nil {
			m.modal = loadingModal("Selecting branch", "the branched transcript")
			return selectBranchCmd(m.ctx, m.client, m.session.ID, *option.event)
		}
	case modalNotice:
		m.modal = nil
		m.reflow()
		if m.session.ID != uuid.Nil && m.sessionCancel == nil {
			return m.startSessionObserver(m.session.ID)
		}
	}
	return nil
}

// workspaceFilesCmd streams the session's workspace off the update loop. A scan
// already in flight for the same cwd is left alone: its chunks are on their way.
func (m *chatModel) workspaceFilesCmd() tea.Cmd {
	cwd := m.session.Cwd
	if cwd == "" || m.filesScan == cwd {
		return nil
	}
	if m.filesCancel != nil {
		m.filesCancel()
	}
	scan := m.scanFiles
	if scan == nil {
		scan = walkWorkspaceFiles
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.filesCancel = cancel
	m.filesScan = cwd
	m.files = nil
	stream := make(chan []string, 4)
	m.filesStream = stream
	go func() {
		defer close(stream)
		scan(cwd, func(batch []string) bool {
			select {
			case stream <- batch:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	return waitWorkspaceFiles(cwd, stream)
}

func waitWorkspaceFiles(cwd string, stream <-chan []string) tea.Cmd {
	return func() tea.Msg {
		files, ok := <-stream
		if !ok {
			return workspaceFilesChunkMsg{cwd: cwd, done: true}
		}
		return workspaceFilesChunkMsg{cwd: cwd, files: files}
	}
}

// requestMatch starts, or coalesces, the picker's fuzzy match. The listing is
// read on the update loop and captured by the command; the backing array is
// append-only, so the command never races with it. One scan runs at a time, and
// a request that arrives mid-scan re-runs it once when it returns.
func (m *chatModel) requestMatch(query string) tea.Cmd {
	p := m.filePicker
	if p == nil {
		return nil
	}
	if p.query != query {
		p.query = query
		p.selected = 0
	}
	if len(m.files) == 0 {
		p.matches = nil
		return nil
	}
	if m.matchRunning {
		if m.matchCancel != nil {
			m.matchCancel.Store(true)
		}
		m.matchDirty = true
		m.matchGen++
		return nil
	}
	m.matchRunning = true
	m.matchGen++
	gen := m.matchGen
	if m.matchCancel != nil {
		m.matchCancel.Store(true)
	}
	cancel := &atomic.Bool{}
	m.matchCancel = cancel
	files := m.files
	return func() tea.Msg {
		return fileMatchesMsg{gen: gen, matches: fuzzyFileMatchesCancelable(files, query, workspacePickLimit, cancel)}
	}
}

// closeFilePicker drops the picker and everything its listing held: the walk is
// cancelled and the paths are released, so a closed picker costs nothing.
func (m *chatModel) closeFilePicker() {
	m.filePicker = nil
	m.resetWorkspaceFiles()
}

func (m *chatModel) resetWorkspaceFiles() {
	if m.filesCancel != nil {
		m.filesCancel()
		m.filesCancel = nil
	}
	if m.matchCancel != nil {
		m.matchCancel.Store(true)
		m.matchCancel = nil
	}
	m.files, m.filesScan, m.filesStream = nil, "", nil
	m.matchRunning, m.matchDirty = false, false
	m.matchGen++
}

func (m *chatModel) submit() tea.Cmd {
	prompt := strings.TrimSpace(m.composer.Value())
	if prompt == "" {
		return nil
	}
	images := append([]contracts.ImageInput(nil), m.pending...)
	if strings.HasPrefix(prompt, "/") && !strings.HasPrefix(prompt, "/skill:") && len(images) == 0 {
		m.composer.Reset()
		m.commandMenu = false
		m.reflow()
		return m.runCommand(prompt)
	}
	if isReadOnlyAgent(m.session.AgentKind) {
		m.appendError(errors.New("this agent does not accept chat messages; open the caller session to continue"))
		m.refreshTranscript(true)
		return nil
	}
	if m.session.ID == uuid.Nil {
		// Keep the draft and attachments so the user can retry once a session
		// exists.
		m.appendError(errors.New("no active session"))
		m.refreshTranscript(true)
		return nil
	}
	if len(images) > 0 && !m.acceptsImages() {
		m.appendError(fmt.Errorf("model %q does not support image input", m.session.Model))
		m.refreshTranscript(true)
		return nil
	}
	m.composer.Reset()
	m.commandMenu = false
	m.reflow()

	// File references are resolved against the workspace inside the send
	// command: one stat per @token, so submitting never walks the tree.
	promptText, cwd := prompt, m.session.Cwd
	// A prompt sent while a turn is running is queued by the session and served
	// next. The turn already in flight owns the status, so it is left as the
	// events reported it.
	ownsWork := !m.working
	if ownsWork {
		// The status the session will confirm; the events overwrite it.
		m.status = contracts.SessionBusy
		m.working = true
		m.workBegan = time.Now()
	}
	m.cancelArmed = false
	m.refreshTranscript(true)
	thinking := m.thinking
	// Attachments are consumed only once dispatch has successfully begun.
	m.pending = nil

	clientMessageID := newClientMessageID()
	if !ownsWork {
		m.pendingSends.Add(clientMessageID)
	}
	return tea.Batch(func() tea.Msg {
		input := contracts.UserInput{
			ClientMessageID: clientMessageID,
			Text:            encodeSkillReferences(encodeFileReferences(promptText, cwd)),
			Images:          images,
		}
		return messageSentMsg{clientMessageID: clientMessageID, ownsWork: ownsWork, err: m.client.SendMessage(m.ctx, input, thinking)}
	}, animationTickCmd())
}

// newClientMessageID names one queued prompt. It has to be unique per send
// rather than derived from the text: the session rewrites the message before it
// reaches the inbox (skill and file references are resolved, MCP resources are
// read into the body), and the same prompt can be sent twice.
func newClientMessageID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return uuid.NewString()
	}
	return "msg_" + hex.EncodeToString(raw[:])
}

func cancelTurnCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		return turnCanceledMsg{err: client.CancelTurn(ctx, id)}
	}
}

func (m *chatModel) moveRelatedSessionSelection(delta int) bool {
	ids := make([]uuid.UUID, 0, len(m.sidecars)+1)
	if m.session.ParentID != uuid.Nil {
		ids = append(ids, m.session.ParentID)
	}
	for _, sidecar := range m.sidecars {
		if sidecar.ID != uuid.Nil && sidecar.ID != m.session.ID {
			ids = append(ids, sidecar.ID)
		}
	}
	if len(ids) == 0 {
		return false
	}
	selected := -1
	for i, id := range ids {
		if id == m.relatedSessionSelection {
			selected = i
			break
		}
	}
	if selected == -1 {
		if delta < 0 {
			selected = len(ids) - 1
		} else {
			selected = 0
		}
	} else {
		selected = (selected + delta + len(ids)) % len(ids)
	}
	m.relatedSessionSelection = ids[selected]
	return true
}

func (m *chatModel) openRelatedSession(id uuid.UUID) tea.Cmd {
	if id == uuid.Nil || id == m.session.ID {
		return nil
	}
	if m.sessionCancel != nil {
		m.sessionCancel()
		m.sessionCancel = nil
	}
	m.sessionObserverID++
	m.sessionStream = nil
	if m.cancelArmed {
		m.workStatus = m.cancelStatus
	}
	m.cancelArmed = false
	m.cancelStatus = ""
	m.relatedSessionSelection = uuid.Nil
	m.modal = loadingModal("Opening session", "the session, its transcripts, its MCP servers and the model it runs on")
	m.reflow()
	return loadSessionCmd(m.ctx, m.client, id)
}

func (m *chatModel) openSessionList() {
	if m.sessionCancel != nil {
		m.sessionCancel()
		m.sessionCancel = nil
	}
	m.sessionObserverID++
	m.sessionStream = nil
	if m.cancelArmed {
		m.workStatus = m.cancelStatus
	}
	m.cancelArmed = false
	m.cancelStatus = ""
	m.modal = loadingModal("Loading sessions", "the saved sessions and where they ran")
	m.reflow()
}

func (m *chatModel) startSessionObserver(sessionID uuid.UUID) tea.Cmd {
	if m.sessionCancel != nil {
		m.sessionCancel()
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.sessionCancel = cancel
	m.sessionObserverID++
	observerID := m.sessionObserverID
	m.sessionStream = make(chan tea.Msg, 256)
	stream := m.sessionStream
	emit := func(message tea.Msg) {
		select {
		case stream <- message:
		case <-ctx.Done():
		}
	}
	join := func() tea.Msg {
		defer cancel()
		err := m.client.JoinSession(ctx, sessionID, func(view glue.SessionView) {
			emit(sessionViewMsg{sessionID: sessionID, observerID: observerID, view: view})
		}, func(event contracts.EventStream) {
			emit(sessionEventMsg{sessionID: sessionID, observerID: observerID, event: event})
		})
		return sessionJoinDoneMsg{sessionID: sessionID, observerID: observerID, err: err}
	}
	return tea.Batch(waitStream(ctx, stream), join)
}

func (m *chatModel) applySessionView(view glue.SessionView) {
	if m.sidecarsSession != view.Meta.ID {
		m.sidecars = nil
		m.sidecarsSession = view.Meta.ID
	}
	m.session = view.Meta
	for _, message := range view.History {
		if message.ClientMessageID != "" {
			m.pendingSends.Remove(message.ClientMessageID)
		}
	}
	m.reapplyBlocks(blocksFromMessages(view.History))
	m.setChecklist(view.Checklist)
	m.mcpPrompts = view.Prompts
	m.mcpResources = view.Resources
	m.mcpStatus = view.MCP
	if view.ActivePolicy != "" {
		m.activePolicy = view.ActivePolicy
		m.availablePolicies = view.AvailablePolicies
	}
	// A server that contributed no tools is only in the agent's log, which is on
	// the other side of the API: say it here, where the operator is, with the
	// reason the manager recorded.
	m.noticeMCPStatus(view.MCP)
	// The in-flight log is replayed through the same handler the live stream
	// uses, so a client that joins mid-generation renders the generation the
	// same way it would have rendered it live.
	for _, event := range view.InFlight {
		m.applySessionEvent(event)
	}
	m.applySessionStatus(view.Status)
	if view.PendingApproval != nil {
		m.showApproval(approvalFromRequest(view.PendingApproval))
	} else {
		m.clearApproval()
	}
	// A client that joins mid-question sees the form; a view without one means
	// the question is no longer outstanding, so any form still up is stale.
	if view.PendingElicitation != nil {
		m.openElicitForm(*view.PendingElicitation)
	} else {
		m.closeElicitForm()
	}
}

func (m *chatModel) applySessionStatus(status contracts.SessionStatus) {
	m.status = status
	switch status {
	case contracts.SessionBusy, contracts.SessionWaitingApproval, contracts.SessionCompacting:
		m.working = true
	case contracts.SessionIdle:
		m.working = false
		m.stopStreaming()
		m.workStatus = ""
		m.cancelArmed = false
	case contracts.SessionCompleted, contracts.SessionMaxIterationExhausted, contracts.SessionTombstone:
		m.working = false
		m.stopStreaming()
		m.workStatus = ""
		m.clearApproval()
	}
	if m.working && m.workBegan.IsZero() {
		m.workBegan = time.Now()
	}
}

func (m *chatModel) applySessionEvent(event contracts.EventStream) tea.Cmd {
	// Only a message's own tokens keep it in flight. Everything else — the
	// usage that closes a generate call, a tool call, a status change — ends
	// it, so the block stops being drawn as plain text and renders its
	// markdown. Leaving this to the individual cases meant an answer stayed
	// raw from its tool call until the next step's first token, which for a
	// long-running tool is the whole tool's lifetime.
	if !isContentDelta(event.Kind) && event.Kind != contracts.EventHITLPolicyChanged {
		m.stopStreaming()
	}
	content := ""
	if event.Content != nil {
		content = *event.Content
	}
	switch event.Kind {
	case contracts.EventSessionTransitionState:
		if contracts.SessionStatus(content) == contracts.SessionBusy {
			// A new turn starts: whatever block the last turn's text used is no
			// longer the one a produced image belongs to.
			m.turnTextBlock = -1
		}
		m.applySessionStatus(contracts.SessionStatus(content))
	case contracts.EventSessionFatal:
		m.applySessionStatus(contracts.SessionTombstone)
		m.appendError(errors.New(content))
	case contracts.EventSubscriberGap:
		m.appendError(errors.New(content))
	case contracts.EventMessageFromAgentInbox:
		if event.ClientMessageID != "" {
			m.pendingSends.Remove(event.ClientMessageID)
		}
		if event.ProjectBriefUpdate != nil {
			m.blocks = append(m.blocks, block{role: "brief", briefRevision: event.ProjectBriefUpdate.Revision})
			break
		}
		if event.LearningJob != nil {
			m.blocks = append(m.blocks, block{role: "learning_job", learningJob: event.LearningJob})
			break
		}
		images := 0
		if event.Attachments != nil {
			images = event.Attachments.ImageCount
		}
		m.blocks = append(m.blocks, block{role: "user", text: content, recall: event.MemoryRecall, imageCount: images})
	case contracts.EventArtifact:
		m.attachArtifacts(event.Artifacts)
	case contracts.EventToolCall:
		if event.ToolCall != nil {
			name := string(event.ToolCall.Function.Name)
			block := -1
			if isSkillTool(name) {
				m.skillNames[event.ToolCall.ID] = skillNameFromCall(*event.ToolCall)
			} else {
				block = m.appendToolEvent("call", contracts.ToolCallDisplay(*event.ToolCall))
			}
			m.toolCallBlocks[event.ToolCall.ID] = block
		} else {
			m.appendToolEvent("call", content)
		}
	case contracts.EventToolResult:
		if event.ToolResult == nil {
			m.appendToolEvent("result", content)
			break
		}
		if isSkillTool(string(event.ToolResult.CallName)) {
			break
		}
		m.applyToolResult(event.ToolResult.CallID, string(event.ToolResult.CallName), string(event.ToolResult.Status), event.ToolResult.Output, event.ToolResult.Error)
	case contracts.EventToolTaskCheckList:
		if event.ToolResult != nil {
			if state, err := decodeTaskChecklist(event.ToolResult.Output); err == nil {
				m.setChecklist(state)
			}
		} else if state, err := decodeTaskChecklist(content); err == nil {
			m.setChecklist(state)
		}
	case contracts.EventChildStatus:
		if event.Child != nil {
			m.upsertSidecar(*event.Child)
		}
	case contracts.EventEvalResult:
		if event.Eval != nil {
			m.blocks = append(m.blocks, block{role: "eval", evalPassed: event.Eval.Passed, text: event.Eval.Output})
		}
	case contracts.EventSkillLoad:
		name := string(contracts.ReadSkillTool)
		if event.ToolResult != nil {
			if loaded := m.skillNames[event.ToolResult.CallID]; loaded != "" {
				name = loaded
			}
		}
		m.blocks = append(m.blocks, block{role: "skill", text: "Skill loaded: " + name})
	case contracts.EventApprovalRequested:
		if event.HITLCall != nil {
			m.showApproval(approvalFromRequest(event.HITLCall))
		}
	case contracts.EventApprovalResolved:
		m.handleApprovalUpdate(ApprovalUpdate{Type: string(event.Kind), Approval: approvalFromRequest(event.HITLCall)})
	case contracts.EventElicitationRequested:
		if event.Elicitation != nil {
			// The form is transient, so the question is written to the
			// transcript here or it is lost from the record entirely.
			m.blocks = append(m.blocks, block{role: "event", text: event.Elicitation.Server + " asks: " + event.Elicitation.Message})
			m.openElicitForm(*event.Elicitation)
		}
	case contracts.EventElicitationResolved:
		if event.ElicitationResult != nil {
			m.blocks = append(m.blocks, block{role: "event", text: "Elicitation " + event.ElicitationResult.Action + elicitContentNote(event.ElicitationResult.Content)})
		}
		// Answering here, answering elsewhere, and tearing the turn down all
		// land as this event; the form the request belongs to must retract.
		if m.modal != nil && m.modal.kind == modalElicit {
			if event.ElicitationResult == nil || event.ElicitationResult.ReqID == m.modal.elicitReqID {
				m.closeElicitForm()
			}
		}
	case contracts.EventHITLPolicyChanged:
		if content == "" || content == m.activePolicy {
			break
		}
		m.activePolicy = content
		m.blocks = append(m.blocks, block{role: "event", text: "Tool policy: " + content})
		return m.flashPolicy()
	case contracts.EventCompactionExecuted:
		if event.Compaction == nil {
			break
		}
		switch {
		case event.Compaction.Err != "" && event.Compaction.Automatic:
			// A manual failure is reported by the /compact result it answers; an
			// automatic one has no caller, so this event is the only report.
			m.stopStreaming()
			m.appendError(errors.New("compaction failed: " + event.Compaction.Err))
		case event.Compaction.Summary != "":
			m.appendDelta(event.Kind, event.Compaction.Summary)
		}
	case contracts.NotifyAgentUsage:
		var usage contracts.TokenUsage
		if json.Unmarshal([]byte(content), &usage) == nil {
			// The report is kept whole, not just the total the status row shows:
			// the stats page reads its parts.
			m.lastUsage = &usage
			m.used = usage.ContextWindowTokens()
		}
	default:
		m.appendDelta(event.Kind, content)
	}
	return nil
}

func blocksFromMessages(history []contracts.ChatMessage) []block {
	records := make([]store.Record, 0, len(history))
	for i := range history {
		message := history[i]
		records = append(records, store.Record{Kind: store.KindMessage, Message: &message})
	}
	return blocksFromRecords(records)
}

func waitStream(ctx context.Context, stream <-chan tea.Msg) tea.Cmd {
	if stream == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case message := <-stream:
			return message
		case <-ctx.Done():
			return nil
		}
	}
}

// ---- image attachments ----

// acceptsImages reports whether an image may be attached to a prompt. The
// harness turns one away only when the server said the model takes text and
// nothing else. A model the server described with no input modality at all — an
// older server that named the field differently, a provider the catalog does not
// cover — is not a model that refuses images, and saying it does would be
// inventing a fact about it. Whether such a model really takes one is the
// provider's call, and its refusal is the truthful one.
func (m *chatModel) acceptsImages() bool {
	if len(m.modalities) == 0 {
		return true
	}
	return slices.Contains(m.modalities, contracts.ModalityImage)
}

// pasteImage kicks off an asynchronous clipboard read. It performs the cheap
// preflight checks synchronously so failures are reported without spawning a
// process.
func (m *chatModel) pasteImage() tea.Cmd {
	if m.modal != nil {
		return nil
	}
	if m.session.ID == uuid.Nil {
		m.appendError(errors.New("no active session"))
		m.refreshTranscript(true)
		return nil
	}
	if !m.acceptsImages() {
		m.appendError(fmt.Errorf("model %q does not support image input", m.session.Model))
		m.refreshTranscript(true)
		return nil
	}
	if len(m.pending) >= vision.MaxImages {
		m.appendError(fmt.Errorf("at most %d images can be attached", vision.MaxImages))
		m.refreshTranscript(true)
		return nil
	}
	if m.clipboard == nil {
		m.appendError(ErrClipboardUnavailable)
		m.refreshTranscript(true)
		return nil
	}
	return pasteImageCmd(m.ctx, m.clipboard)
}

func pasteImageCmd(ctx context.Context, reader Clipboard) tea.Cmd {
	return func() tea.Msg {
		data, err := reader.ReadImage(ctx)
		if err != nil {
			return clipboardImageMsg{err: err}
		}
		// Decoding is CPU-heavy for large images, so it runs here, off the
		// Bubble Tea update loop.
		image, err := vision.ValidateImage(data)
		if err != nil {
			return clipboardImageMsg{err: err}
		}
		return clipboardImageMsg{image: image}
	}
}

func (m *chatModel) handleClipboardImage(msg clipboardImageMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.appendError(clipboardError(msg.err))
		m.refreshTranscript(true)
		return m, nil
	}
	if m.session.ID == uuid.Nil {
		m.appendError(errors.New("no active session"))
		m.refreshTranscript(true)
		return m, nil
	}
	if !m.acceptsImages() {
		m.appendError(fmt.Errorf("model %q does not support image input", m.session.Model))
		m.refreshTranscript(true)
		return m, nil
	}
	if len(m.pending) >= vision.MaxImages {
		m.appendError(fmt.Errorf("at most %d images can be attached", vision.MaxImages))
		m.refreshTranscript(true)
		return m, nil
	}
	image := msg.image
	candidate := append(append([]contracts.ImageInput(nil), m.pending...), image)
	if err := vision.ValidateBatch(candidate); err != nil {
		m.appendError(err)
		m.refreshTranscript(true)
		return m, nil
	}
	image.Name = clipboardImageName(len(m.pending)+1, image.MediaType)
	m.pending = append(m.pending, image)
	m.reflow()
	return m, nil
}

func clipboardError(err error) error {
	switch {
	case errors.Is(err, ErrClipboardUnavailable):
		return errors.New("clipboard image paste is unavailable: install wl-paste, xclip, or pngpaste")
	case errors.Is(err, ErrClipboardEmpty):
		return errors.New("no image found on the clipboard")
	case errors.Is(err, ErrClipboardTooLarge):
		return fmt.Errorf("clipboard image exceeds the %d MB limit", vision.MaxImageBytes>>20)
	default:
		return err
	}
}

// artifactBadgeLabel names a model-produced image in the transcript. That chip
// is clickable and saves the image into the session workspace.
const artifactBadgeLabel = "Gen Image"

// renderImageBadges renders the chips for a set of images. label names what the
// images came from: the user attached them, or the model produced them.
func (m *chatModel) renderImageBadges(count int, label string, style lipgloss.Style) string {
	if count <= 0 {
		return ""
	}
	badges := make([]string, 0, count)
	for i := range count {
		badges = append(badges, style.Render(fmt.Sprintf("[%s %d]", label, i+1)))
	}
	return strings.Join(badges, " ")
}

// clearAttachments drops every staged image. Ctrl+U is the explicit action
// because the composer carries no marker text to delete.
func (m *chatModel) clearAttachments() {
	if len(m.pending) == 0 {
		return
	}
	m.pending = nil
	m.reflow()
}

func (m *chatModel) runCommand(command string) tea.Cmd {
	if strings.HasPrefix(command, "/rename") {
		name := strings.TrimSpace(strings.TrimPrefix(command, "/rename"))
		if m.session.ID == uuid.Nil {
			m.appendError(errors.New("no active session"))
			m.refreshTranscript(true)
			return nil
		}
		if name == "" {
			m.appendError(errors.New("usage: /rename <name>"))
			m.refreshTranscript(true)
			return nil
		}
		return renameSessionCmd(m.ctx, m.client, m.session.ID, name)
	}
	fields := strings.Fields(command)
	for _, prompt := range m.mcpPrompts {
		if len(fields) == 0 || fields[0] != "/"+prompt.Server+":"+prompt.Name {
			continue
		}
		if m.session.ID == uuid.Nil {
			m.appendError(errors.New("no active session"))
			m.refreshTranscript(true)
			return nil
		}
		arguments := make(map[string]string, len(fields)-1)
		for _, field := range fields[1:] {
			key, value, ok := strings.Cut(field, "=")
			if !ok || key == "" {
				m.appendError(fmt.Errorf("usage: /%s:%s [key=value ...]", prompt.Server, prompt.Name))
				m.refreshTranscript(true)
				return nil
			}
			arguments[key] = value
		}
		if promptArgsNeeded(prompt, arguments) {
			return m.openPromptArgsForm(prompt, arguments)
		}
		return renderMCPPromptCmd(m.ctx, m.client, m.session.ID, prompt.Server, prompt.Name, arguments)
	}
	switch command {
	case "/model":
		if isReadOnlyAgent(m.session.AgentKind) {
			m.showNotice("Agent is read-only", "Switch models from the caller session.", false)
			return nil
		}
		m.modal = loadingModal("Loading models", "the model providers and the models they offer")
		return listProvidersCmd(m.ctx, m.client, true)
	case "/sessions":
		m.openSessionList()
		return listSessionsCmd(m.ctx, m.client)
	case "/new":
		return m.startNewSession()
	case "/compact":
		if isReadOnlyAgent(m.session.AgentKind) {
			m.showNotice("Agent is read-only", "Manual compaction is unavailable for this agent.", false)
			return nil
		}
		if m.session.ID == uuid.Nil {
			m.appendError(errors.New("no active session"))
			m.refreshTranscript(true)
			return nil
		}
		m.working, m.workBegan = true, time.Now()
		return tea.Batch(compactCmd(m.ctx, m.client, m.session.ID), animationTickCmd())
	case "/timeline":
		m.modal = loadingModal("Loading timeline", "the session transcripts")
		return loadTimelineCmd(m.ctx, m.client, m.session.ID)
	case "/report":
		if m.session.ID == uuid.Nil {
			m.appendError(errors.New("no active session"))
			m.refreshTranscript(true)
			return nil
		}
		m.blocks = append(m.blocks, block{role: "event", text: "building report…"})
		m.refreshTranscript(true)
		return saveReportCmd(m.ctx, m.client, m.session.ID, m.session.Cwd)
	case "/help":
		m.blocks = append(m.blocks, block{role: "system", text: strings.Join([]string{
			"Enter sends · Shift+Enter adds a line · PageUp/PageDown scroll · Ctrl+O sessions · Ctrl+N new · Ctrl+T thinking · Shift+Tab policy",
			"Ctrl+V paste image · Ctrl+U clear images",
			"Mouse: drag over the transcript to copy it · hold at an edge to scroll · wheel to scroll",
			"/new · /sessions · /model · /compact · /timeline · /report · /rename · /quit",
			"MCP prompts: /server:prompt [key=value ...]",
		}, "\n")})
		m.refreshTranscript(true)
	case "/quit", "/exit":
		return tea.Quit
	default:
		m.appendError(fmt.Errorf("unknown command %q", command))
		m.refreshTranscript(true)
	}
	return nil
}

// promptFor returns the MCP prompt behind a "/server:name" command name.
func (m *chatModel) promptFor(name string) (contracts.MCPPrompt, bool) {
	for _, prompt := range m.mcpPrompts {
		if "/"+prompt.Server+":"+prompt.Name == name {
			return prompt, true
		}
	}
	return contracts.MCPPrompt{}, false
}

// promptArgsNeeded is the rule that decides whether a prompt opens the argument
// form: it declares arguments, and a required one has no value once the preset
// is filled in. A prompt that fails it keeps the inline key=value path.
func promptArgsNeeded(prompt contracts.MCPPrompt, preset map[string]string) bool {
	if len(prompt.Arguments) == 0 {
		return false
	}
	for _, argument := range prompt.Arguments {
		if argument.Required && strings.TrimSpace(preset[argument.Name]) == "" {
			return true
		}
	}
	return false
}

// openPromptArgsForm opens the argument form, pre-filling values already typed.
func (m *chatModel) openPromptArgsForm(prompt contracts.MCPPrompt, preset map[string]string) tea.Cmd {
	fields := make([]promptField, 0, len(prompt.Arguments))
	for _, argument := range prompt.Arguments {
		if argument.Name == "" {
			continue
		}
		fields = append(fields, promptField{
			name:     argument.Name,
			help:     argument.Description,
			required: argument.Required,
			input:    promptArgInput(argument.Description, preset[argument.Name]),
		})
	}
	focus := -1
	for i, field := range fields {
		if field.required && strings.TrimSpace(field.input.Value()) == "" {
			focus = i
			break
		}
	}
	if focus < 0 {
		for i, field := range fields {
			if strings.TrimSpace(field.input.Value()) == "" {
				focus = i
				break
			}
		}
	}
	if focus < 0 {
		focus = len(fields) - 1
	}
	m.modal = &modalModel{
		kind: modalPromptArgs, title: prompt.Server + ":" + prompt.Name, body: prompt.Description,
		required: false, promptServer: prompt.Server, promptName: prompt.Name,
		promptFields: fields, promptFocus: focus,
	}
	m.modal.layoutPromptArgs(m.width)
	m.reflow()
	return nil
}

// promptArgInput builds one argument's textarea: a single line carrying the
// argument's description as its placeholder, styled like the composer so a
// value is typed the way text is typed everywhere else.
func promptArgInput(help, value string) textarea.Model {
	input := textarea.New()
	input.Placeholder = help
	input.ShowLineNumbers = false
	input.DynamicHeight = true
	input.MinHeight = 1
	input.MaxHeight = 1
	// An argument is a value, not a document: no gutter, and enter renders the
	// form instead of opening a new line.
	input.SetPromptFunc(0, func(textarea.PromptInfo) string { return "" })
	input.KeyMap.InsertNewline.SetKeys("ctrl+alt+enter")
	styleTextarea(&input, false)
	input.SetValue(strings.TrimSpace(value))
	return input
}

// submitPromptArgs renders the prompt from the form's values. A blank value is
// left out of the map, so the server sees its own default.
func (m *chatModel) submitPromptArgs() tea.Cmd {
	values := make(map[string]string, len(m.modal.promptFields))
	for _, field := range m.modal.promptFields {
		value := strings.TrimSpace(field.input.Value())
		if value == "" {
			continue
		}
		values[field.name] = value
	}
	server, name := m.modal.promptServer, m.modal.promptName
	m.modal = loadingModal("Rendering "+server+":"+name, "the prompt and the messages it returns")
	return renderMCPPromptCmd(m.ctx, m.client, m.session.ID, server, name, values)
}

// elicitSchema is the slice of JSON Schema an elicitation form reads: the
// object's properties, the names it requires, and each property's own type and
// value constraints. It is only ever read, never validated as JSON Schema.
type elicitSchema struct {
	Required   []string                  `json:"required"`
	Properties map[string]elicitProperty `json:"properties"`
}

type elicitProperty struct {
	Type        string            `json:"type"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Required    bool              `json:"required"`
	Enum        []json.RawMessage `json:"enum"`
	EnumNames   []string          `json:"enumNames"`
}

// openElicitForm shows an elicitation's question as a full-page form. The same
// request already on screen is left alone; a different one replaces it.
func (m *chatModel) openElicitForm(req contracts.ElicitationRequest) {
	if m.modal != nil && m.modal.kind == modalElicit && m.modal.elicitReqID == req.ID {
		return
	}
	fields := buildElicitFields(req.Schema)
	focus := 0
	for i, field := range fields {
		if field.required && elicitRowProblem(field) != "" {
			focus = i
			break
		}
	}
	server := req.Server
	if server == "" {
		server = "MCP server"
	}
	m.modal = &modalModel{
		kind: modalElicit, title: server + " asks", body: req.Message,
		required:    false,
		elicitReqID: req.ID, elicitServer: req.Server, elicitMessage: req.Message,
		elicitFields: fields, elicitFocus: focus,
	}
	m.modal.layoutElicitFields(m.width)
	m.reflow()
}

// closeElicitForm retracts the elicitation form when the request it answers is
// no longer outstanding: answered here, answered elsewhere, or torn down.
func (m *chatModel) closeElicitForm() {
	if m.modal != nil && m.modal.kind == modalElicit {
		m.modal = nil
		m.reflow()
	}
}

// buildElicitFields turns a request's schema into form rows. Required
// properties come first, in the schema's required order, then every other
// property alphabetically: a Go map loses the schema's order, so it is restored
// here. A schema that will not parse yields no rows, and the user can still
// accept or cancel the question.
func buildElicitFields(raw json.RawMessage) []promptField {
	if len(raw) == 0 {
		return nil
	}
	var schema elicitSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil
	}
	names := elicitFieldOrder(schema)
	fields := make([]promptField, 0, len(names))
	for _, name := range names {
		property := schema.Properties[name]
		field := promptField{
			name:       name,
			label:      property.Title,
			help:       property.Description,
			required:   property.Required || slices.Contains(schema.Required, name),
			elicitKind: elicitKindFor(property),
		}
		placeholder := property.Description
		if field.elicitKind == elicitEnum {
			field.enumValues = enumStrings(property.Enum)
			placeholder = enumPlaceholder(field.enumValues, property.EnumNames)
		}
		field.input = promptArgInput(placeholder, "")
		fields = append(fields, field)
	}
	return fields
}

// elicitFieldOrder lists the properties in the order the form shows them:
// required first, in the required array's order, then the rest sorted. Names
// that name no property, and repeats, are dropped.
func elicitFieldOrder(schema elicitSchema) []string {
	seen := make(map[string]bool, len(schema.Properties))
	order := make([]string, 0, len(schema.Properties))
	for _, name := range schema.Required {
		if _, ok := schema.Properties[name]; !ok || seen[name] {
			continue
		}
		seen[name] = true
		order = append(order, name)
	}
	rest := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	return append(order, rest...)
}

// elicitKindFor maps a property's JSON Schema type to the row that edits it. A
// missing type is a string, and an unrecognised type falls back to text so an
// unexpected schema still renders rather than crashes.
func elicitKindFor(property elicitProperty) elicitFieldKind {
	if len(property.Enum) > 0 {
		return elicitEnum
	}
	switch property.Type {
	case "number":
		return elicitNumber
	case "integer":
		return elicitInteger
	case "boolean":
		return elicitBoolean
	default:
		return elicitText
	}
}

// enumStrings renders an enum's members as the text a user types. A member that
// is not a JSON string keeps its literal form.
func enumStrings(enum []json.RawMessage) []string {
	values := make([]string, 0, len(enum))
	for _, raw := range enum {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			values = append(values, text)
			continue
		}
		values = append(values, strings.TrimSpace(string(raw)))
	}
	return values
}

// enumPlaceholder lists what an enum row accepts, preferring the schema's
// enumNames as the readable name where it supplies them.
func enumPlaceholder(values, names []string) string {
	display := make([]string, len(values))
	for i, value := range values {
		if i < len(names) && names[i] != "" {
			display[i] = names[i] + " (" + value + ")"
			continue
		}
		display[i] = value
	}
	return "one of: " + strings.Join(display, ", ")
}

// elicitContent assembles the accepted content from the form's rows. A blank
// optional row is left out, so the server sees its own default; a blank required
// row, or a value that fails its row's type or enum check, blocks acceptance and
// returns the reason. The SDK validates the accepted content against the schema
// and fails the whole elicitation if it does not match.§(go-sdk mcp/client.go
// elicit → resolved.Validate), so catching a mismatched value here saves the
// tool call.
func elicitContent(fields []promptField) (map[string]any, string) {
	content := make(map[string]any, len(fields))
	for _, field := range fields {
		if problem := elicitRowProblem(field); problem != "" {
			return nil, problem
		}
		if field.elicitKind == elicitBoolean {
			// A boolean always has a value, so it is always sent.
			content[field.name] = field.boolValue
			continue
		}
		value := strings.TrimSpace(field.input.Value())
		if value == "" {
			continue
		}
		switch field.elicitKind {
		case elicitNumber:
			number, _ := strconv.ParseFloat(value, 64)
			content[field.name] = number
		case elicitInteger:
			number, _ := strconv.ParseInt(value, 10, 64)
			content[field.name] = number
		default:
			content[field.name] = value
		}
	}
	return content, ""
}

// elicitContentNote renders an accepted answer for the transcript. The keys are
// sorted so the same answer always reads the same way.
func elicitContentNote(content map[string]any) string {
	if len(content) == 0 {
		return ""
	}
	keys := make([]string, 0, len(content))
	for key := range content {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", key, content[key]))
	}
	return ": " + strings.Join(parts, ", ")
}

// elicitRowProblem reports why a row blocks acceptance, or "" when it does not.
func elicitRowProblem(field promptField) string {
	if field.elicitKind == elicitBoolean {
		return ""
	}
	value := strings.TrimSpace(field.input.Value())
	if value == "" {
		if field.required {
			return "fill " + elicitLabel(field)
		}
		return ""
	}
	switch field.elicitKind {
	case elicitNumber:
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return elicitLabel(field) + " must be a number"
		}
	case elicitInteger:
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			return elicitLabel(field) + " must be a whole number"
		}
	case elicitEnum:
		if !slices.Contains(field.enumValues, value) {
			return elicitLabel(field) + " must be one of " + strings.Join(field.enumValues, ", ")
		}
	}
	return ""
}

// elicitBlocker reports the first row that blocks acceptance, or "".
func elicitBlocker(fields []promptField) string {
	for _, field := range fields {
		if problem := elicitRowProblem(field); problem != "" {
			return problem
		}
	}
	return ""
}

// submitElicit answers the question and closes the form. The form is gone before
// the request lands, so a refusal has to surface from the result.
func (m *chatModel) submitElicit(action string, content map[string]any) tea.Cmd {
	reqID := m.modal.elicitReqID
	m.modal = nil
	m.reflow()
	return resolveElicitationCmd(m.ctx, m.client, m.session.ID, reqID, action, content)
}

func (m *chatModel) View() tea.View {
	if m.width <= 0 || m.height <= 0 {
		return tea.NewView("")
	}
	var base string
	if m.modal != nil {
		// A modal is a screen of its own: the chat behind it is not built at
		// all, so a keystroke on a 4k-event branch timeline costs the rows it
		// shows and nothing else.
		//
		// The stats page is the one screen that draws a session's own moves, and
		// the session keeps reporting while it is up, so its snapshot is rebuilt
		// for the frame it is drawing.
		if m.modal.kind == modalStats {
			m.modal.stats = m.sessionStats()
		}
		base = renderSelectionScreen(m.modal, m.width, m.height, m.styles)
	} else {
		header := m.headerView()
		status := m.statusView()
		sessionRow := m.sessionRowView()
		checklist := m.checklistView()
		hitl := m.hitlView()
		commands := m.commandMenuView()
		picker := renderFilePicker(m.filePicker, m.width, m.styles)
		if m.resourcePicker != nil {
			picker = renderResourcePicker(m.resourcePicker, m.width, m.styles)
		}
		attachments := m.attachmentsView()
		composer := m.composerView()
		transcript := m.viewport.View()
		if m.transcriptHeight() > 0 && len(m.areas) > 1 {
			vpOut := lipgloss.NewStyle().Width(m.areas[1].width - 1).Render(transcript)
			bar := scrollbar(m.transcriptHeight(), m.scrollPosition(), m.scrollVisible(), m.styles.scrollTrack, m.styles.scrollThumb)
			transcript = lipgloss.JoinHorizontal(lipgloss.Top, vpOut, bar)
		}
		parts := []string{header, transcript, hitl, checklist, sessionRow, commands, picker, attachments, composer, status}
		if len(m.areas) == len(parts) {
			parts[5] = m.commandMenuViewForHeight(m.areas[5].height)
			for i := range parts {
				parts[i] = fitArea(m.areas[i], parts[i])
			}
		}
		visibleParts := make([]string, 0, len(parts))
		for _, part := range parts {
			if part != "" {
				visibleParts = append(visibleParts, part)
			}
		}
		base = lipgloss.JoinVertical(lipgloss.Left, visibleParts...)
	}
	v := tea.NewView(base)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = appName + " · Chat"
	if m.modal != nil {
		section := m.modal.title
		if m.modal.kind == modalSessions {
			section = "Session workspace"
		}
		v.WindowTitle = appName + " · " + section
	}
	v.BackgroundColor = themeBackground()
	v.ForegroundColor = themeForeground()
	return v
}

// reflow lays out the chrome and gives the transcript the space that is left.
// It re-syncs the window only when the transcript's share of the screen changed:
// a same-shape reflow leaves the viewport exactly as it was.
func (m *chatModel) reflow() {
	if m.width <= 0 || m.height <= 0 {
		return
	}
	previousViewportWidth := m.viewport.Width()
	previousViewportHeight := m.viewport.Height()
	wasAtBottom := m.atBottom()
	m.refreshComposerState()
	m.composer.SetWidth(contentWidth(m.styles.composer, m.width))
	header := m.headerView()
	status := m.statusView()
	sessionRow := m.sessionRowView()
	checklist := m.checklistView()
	hitl := m.hitlView()
	commands := m.commandMenuView()
	picker := renderFilePicker(m.filePicker, m.width, m.styles)
	if m.resourcePicker != nil {
		picker = renderResourcePicker(m.resourcePicker, m.width, m.styles)
	}
	attachments := m.attachmentsView()
	composer := m.composerView()
	m.areas = layoutRows(m.width, m.height, intrinsic(header), fill(), intrinsic(hitl), intrinsic(checklist), intrinsic(sessionRow), intrinsic(commands), intrinsic(picker), intrinsic(attachments), intrinsic(composer), intrinsic(status))
	main := m.areas[1]
	vpWidth := max(main.width-1, 1) // reserve 1 col for scrollbar
	m.viewport.SetWidth(vpWidth)
	m.viewport.SetHeight(main.height)
	// A selection names cells of rendered lines, and a new width re-wraps every
	// one of them, so those cells stop existing. The selection goes with the
	// width that defined it.
	if previousViewportWidth != vpWidth {
		m.selection, m.selecting = nil, false
	}
	if previousViewportWidth != vpWidth || previousViewportHeight != main.height {
		m.refreshTranscript(wasAtBottom)
	}
}

func (m *chatModel) headerView() string {
	content := m.styles.heading("Chat", everforest.Surface)
	content = xansi.Truncate(content, contentWidth(m.styles.header, m.width), "…")
	return fullWidth(m.styles.header, m.width, content)
}

func (m *chatModel) statusView() string {
	separator := m.styles.status.Render("  ·  ")
	var rest string
	if m.session.ID == uuid.Nil {
		rest = m.styles.status.Render("choose a session to begin")
	} else {
		used := m.contextUsed()
		window := m.contextWindowSize()
		pct := 0
		if window > 0 {
			pct = min(int(used*100/window), 100)
		}
		thinking := m.thinking
		if thinking == "" {
			thinking = "off"
		}
		fields := []string{
			m.styles.status.Render(fmt.Sprintf("%s (%s)", m.session.Model, m.session.Provider)),
		}
		if m.session.Cwd != "" {
			fields = append(fields, m.styles.status.Render(m.session.Cwd))
		}
		fields = append(fields,
			m.styles.active.Render("thinking "+string(thinking)),
			m.styles.status.Render("ctx ")+contextProgressBar(m.styles, pct, 6)+m.styles.status.Render(fmt.Sprintf(" %s/%s", tokenCount(used), tokenCount(window))),
		)
		rest = strings.Join(fields, separator)
	}
	return fullWidth(lipgloss.NewStyle().PaddingLeft(1).PaddingRight(1), m.width, rest)
}

// attachmentsView shows the staged attachments as [Image N] chips above the
// composer. The composer text itself stays clean.
func (m *chatModel) attachmentsView() string {
	if len(m.pending) == 0 {
		return ""
	}
	return fullWidth(lipgloss.NewStyle().PaddingLeft(1).PaddingRight(1), m.width, m.renderImageBadges(len(m.pending), "Image", m.styles.imageBadge))
}

// checklistView is the task checklist, rendered above the status row. It is
// turn state rather than chrome, so it sits with the transcript instead of
// stacking on top of the input.
func (m *chatModel) checklistView() string {
	checklist := m.taskChecklistView(max(m.width-1, 1))
	if checklist == "" {
		return ""
	}
	return fullWidth(lipgloss.NewStyle().PaddingLeft(1), m.width, checklist)
}

// sessionRowView is the row above the composer: which session this is, what
// kind of agent runs it, and what the session is doing. The spinner and the
// elapsed time belong to the turn in flight, so they sit beside the status only
// while one is running.
// sessionRowView is the row above the composer: the marks that describe the
// session, then the session name in the room left over. Every mark is a glyph
// and the word it stands for, the way the session list names them, and the whole
// run sits flush right, where the status row always was. The spinner and the
// elapsed time belong to the turn in flight, so they appear only while one runs.
func (m *chatModel) sessionRowView() string {
	if m.session.ID == uuid.Nil {
		return ""
	}
	separator := m.styles.status.Render("  ·  ")
	status := describeSessionStatus(m.status, m.styles)

	kindGlyph, kindStyle := agentKindMark(m.session.AgentKind, m.styles)
	kindWord := agentKindLabel(m.session.AgentKind)

	kindGroup := func(withWord bool) string {
		if kindGlyph == "" {
			return ""
		}
		if withWord && kindWord != "" {
			return kindStyle.Render(kindGlyph + " " + kindWord)
		}
		return kindStyle.Render(kindGlyph)
	}
	statusGroup := func(withWord bool) string {
		if withWord {
			return m.sessionStatusView()
		}
		return status.style.Render(status.glyph)
	}
	groups := func(withWords bool) string {
		fields := make([]string, 0, 4)
		for _, group := range []string{kindGroup(withWords), statusGroup(withWords)} {
			if group != "" {
				fields = append(fields, group)
			}
		}
		if m.working {
			fields = append(fields, m.styles.statusBusy.Render(fmt.Sprintf("%s %s", spinnerFrame(m.workBegan), time.Since(m.workBegan).Round(time.Second))))
		}
		// Transient activity: a provider retry notice, or the cancel prompt.
		if detail := m.workStatus; detail != "" {
			fields = append(fields, m.styles.statusBusy.Render(detail))
		}
		return strings.Join(fields, separator)
	}

	inner := max(m.width-2, 1)
	// trail renders the run at the right edge: the key that opens the session's
	// own page, then the marks that describe it. The marks stay on the edge, so
	// the hint is what a tight row gives up, before the name does.
	hint := m.statsHintView()
	trail := func(withWords, withHint bool) string {
		run := groups(withWords)
		if withHint && hint != "" {
			run = hint + separator + run
		}
		return run
	}
	// The words are the first thing to go, exactly as in the session list: the
	// glyphs still carry the kind and the status.
	marks := trail(false, false)
	if inner-lipgloss.Width(trail(true, false))-sessionRowGap >= minSessionNameRoom {
		marks = trail(true, false)
	}
	if inner-lipgloss.Width(trail(true, true))-sessionRowGap >= minSessionNameRoom {
		marks = trail(true, true)
	}
	name := ""
	if room := inner - lipgloss.Width(marks) - sessionRowGap; room >= minSessionNameRoom {
		name = m.session.Name
		if name == "" {
			name = "Untitled session"
		}
		name = m.styles.sessionName.Render(truncateLine(name, room))
	}
	gap := strings.Repeat(" ", max(inner-lipgloss.Width(name)-lipgloss.Width(marks), 0))
	// The blank row above is what separates the session row from the transcript;
	// the bottom line sits flush against the composer.
	line := " " + name + gap + marks + " "
	if parent := m.parentRowView(); parent != "" {
		line += "\n" + parent
	}
	if children := m.sidecarRowsView(); children != "" {
		line += "\n" + children
	}
	return m.styles.statusRow.PaddingTop(1).Render(line)
}

// parentRowView identifies the caller directly beneath a child session. The
// upward-left arrow keeps the relationship distinct from an agent-kind mark.
func (m *chatModel) parentRowView() string {
	if m.session.ParentID == uuid.Nil {
		return ""
	}
	inner := max(m.width-2, 1)
	treePrefix := "↖ "
	if inner <= lipgloss.Width(treePrefix) {
		return " " + sessionTree(truncateLine(treePrefix, inner), m.styles.statusRow.PaddingRight(0)) + " "
	}
	kindGlyph, kindStyle := agentKindMark(m.parentAgentKind, m.styles)
	kindPrefix := ""
	if kindGlyph != "" {
		kindPrefix = kindGlyph + " "
	}
	if lipgloss.Width(treePrefix)+lipgloss.Width(kindPrefix) > inner {
		kindPrefix = ""
	}
	name := strings.TrimSpace(m.parentName)
	if name == "" {
		name = "Untitled session"
	}
	name = truncateLine(name, inner-lipgloss.Width(treePrefix)-lipgloss.Width(kindPrefix))
	gap := strings.Repeat(" ", max(inner-lipgloss.Width(treePrefix)-lipgloss.Width(kindPrefix)-lipgloss.Width(name), 0))
	if m.relatedSessionSelection == m.session.ParentID {
		return " " + m.styles.screenSel.Width(inner).Render(treePrefix+kindPrefix+name+gap) + " "
	}
	return " " +
		sessionTree(treePrefix, m.styles.statusRow.PaddingRight(0)) +
		kindStyle.Render(kindPrefix) +
		m.styles.sessionName.Render(name) +
		gap +
		" "
}

// upsertSidecar folds one report into the row for the session that sent it. A
// session that has not reported yet gets a row; one that has is updated in
// place, so a child keeps one row for its whole run. A report seen while
// watching a different session than the rows belong to replaces them, the same
// way a view of that session would.
func (m *chatModel) upsertSidecar(status contracts.ChildStatus) {
	if m.sidecarsSession != m.session.ID {
		m.sidecars = nil
		m.sidecarsSession = m.session.ID
	}
	for i := range m.sidecars {
		if m.sidecars[i].ID == status.ID {
			// A child that has finished keeps the status it finished on. A
			// report can land after the one that ended it — a refresh racing
			// the close that superseded it — and letting it through would put
			// the row back on a status the child has left for good, with no
			// later report coming to correct it.
			if contracts.IsInConcludedState(m.sidecars[i].AgentKind, m.sidecars[i].Status) {
				return
			}
			m.sidecars[i] = status
			return
		}
	}
	m.sidecars = append(m.sidecars, status)
	m.sidecarScroll = max(len(m.sidecars)-maxSidecarVisible, 0)
}

// sidecarRowsView lists the sessions this one delegated to, so a caller blocked
// on a sidecar still shows what that sidecar is doing. Each child gets one row
// wearing the marks the session list gives it, so a sidecar reads the same on
// both screens. A row is state like the session's own name and status: it stays
// until the session is left, and each report the child sends updates it in
// place, whether or not the caller's own turn is still running.
func (m *chatModel) sidecarRowsView() string {
	if len(m.sidecars) == 0 {
		return ""
	}
	total := len(m.sidecars)
	visible := min(total, maxSidecarVisible)

	// Clamp scroll: default to bottom.
	maxScroll := max(total-visible, 0)
	if m.sidecarScroll > maxScroll {
		m.sidecarScroll = maxScroll
	}
	if m.sidecarScroll < 0 {
		m.sidecarScroll = 0
	}
	start := m.sidecarScroll
	end := min(start+visible, total)

	needsScroll := total > visible
	// The parent sessionRowView wraps with statusRow which has PaddingRight(1),
	// so the visible content is 1 col narrower than m.width on each side.
	inner := max(m.width-3, 1)
	if needsScroll {
		inner = max(inner-1, 1) // reserve 1 col for scrollbar
	}
	rows := make([]string, 0, visible)
	// The row style carries a right pad for the single-line session row; the
	// tree is painted through it, so it must not add a column of its own.
	treeRow := m.styles.statusRow.PaddingRight(0)
	for i := start; i < end; i++ {
		child := m.sidecars[i]
		tree := "├─ "
		if i == total-1 {
			tree = "└─ "
		}
		kindGlyph, kindStyle := agentKindMark(child.AgentKind, m.styles)
		status := describeSessionStatus(child.Status, m.styles)
		kindPrefix := ""
		if kindGlyph != "" {
			kindPrefix = kindGlyph + " "
		}

		name := strings.TrimSpace(child.Name)
		if name == "" {
			name = "sidecar"
		}
		tail := status.glyph + " " + status.label
		if inner-lipgloss.Width(tree)-lipgloss.Width(kindPrefix)-lipgloss.Width(tail) < 2 {
			tail = status.glyph
		}
		nameRoom := max(inner-lipgloss.Width(tree)-lipgloss.Width(kindPrefix)-lipgloss.Width(tail)-1, 0)
		switch {
		case nameRoom < 2:
			name = ""
		default:
			name = truncateLine(name, nameRoom)
		}
		gap := strings.Repeat(" ", max(inner-lipgloss.Width(tree)-lipgloss.Width(kindPrefix)-lipgloss.Width(name)-lipgloss.Width(tail), 1))
		if m.relatedSessionSelection == child.ID {
			rows = append(rows, " "+m.styles.screenSel.Width(inner).Render(tree+kindPrefix+name+gap+tail)+" ")
			continue
		}

		rows = append(rows, " "+
			sessionTree(tree, treeRow)+
			kindStyle.Render(kindPrefix)+
			m.styles.sessionName.Render(name)+
			gap+
			status.style.Render(tail)+
			" ")
	}
	content := strings.Join(rows, "\n")
	if needsScroll {
		content = lipgloss.NewStyle().Width(inner + 2).Render(content) // +2 for the 1-space padding each side
		pos := 0.0
		if maxScroll > 0 {
			pos = float64(m.sidecarScroll) / float64(maxScroll)
		}
		vis := float64(visible) / float64(total)
		bar := scrollbar(visible, pos, vis, m.styles.scrollTrack, m.styles.scrollThumb)
		content = lipgloss.JoinHorizontal(lipgloss.Top, content, bar)
	}
	return content
}

// sessionRowGap is the space kept between the session name and the marks, and
// minSessionNameRoom is the room below which the name says too little to take
// space from them.
const (
	sessionRowGap      = 4
	minSessionNameRoom = 12
)

// sessionStatusView renders the status the session reported for itself. Every
// status has its own label and colour, so a session waiting on an approval or
// one that has concluded never reads the same as one that is simply idle.
func (m *chatModel) sessionStatusView() string {
	descriptor := describeSessionStatus(m.status, m.styles)
	return descriptor.style.Render(descriptor.glyph + " " + descriptor.label)
}

// tokenCount renders a token total compactly: 950, 41.2k, 128k, 1.2M. The
// status line has one row to say how much context is in use, and a raw 128000
// does not fit beside the bar.
func tokenCount(tokens uint64) string {
	for _, unit := range []struct {
		divisor uint64
		suffix  string
	}{{1_000_000, "M"}, {1_000, "k"}} {
		if tokens < unit.divisor {
			continue
		}
		whole := tokens / unit.divisor
		remainder := (tokens % unit.divisor) * 10 / unit.divisor
		if whole < 100 && remainder > 0 {
			return fmt.Sprintf("%d.%d%s", whole, remainder, unit.suffix)
		}
		return fmt.Sprintf("%d%s", whole, unit.suffix)
	}
	return fmt.Sprintf("%d", tokens)
}

// contextBarLevels splits a cell into eighths, so a short bar still moves in
// small steps: six cells carry forty-eight positions instead of six.
var contextBarLevels = [...]string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉", "█"}

// contextProgressBar draws the context bar as a run of filled cells, a partial
// boundary cell, and dim cells for what is left.
func contextProgressBar(styles harnessStyles, percent, width int) string {
	eighths := min(max(percent, 0), 100) * width * 8 / 100
	full, partial := eighths/8, eighths%8
	if percent > 0 && full == 0 && partial == 0 {
		partial = 1
	}
	if full >= width {
		full, partial = width, 0
	}
	filled := strings.Repeat("█", full) + contextBarLevels[partial]
	return styles.active.Render(filled) +
		styles.tokenRest.Render(strings.Repeat("░", max(width-lipgloss.Width(filled), 0)))
}

const maxChecklistVisible = 3
const maxSidecarVisible = 2

// setChecklist updates the checklist and pins the scroll to the bottom.
func (m *chatModel) setChecklist(state contracts.TaskChecklistState) {
	m.checklist = state
	m.checklistScroll = max(len(state.Items)-maxChecklistVisible, 0)
}

func (m *chatModel) taskChecklistView(width int) string {
	if len(m.checklist.Items) == 0 {
		return ""
	}
	completed := 0
	for _, item := range m.checklist.Items {
		if item.Status == contracts.TaskCompleted {
			completed++
		}
	}
	heading := m.styles.muted.Bold(true).Render(fmt.Sprintf("Task Checklist %d/%d complete", completed, len(m.checklist.Items)))

	total := len(m.checklist.Items)
	visible := min(total, maxChecklistVisible)

	// Clamp scroll: default to bottom.
	maxScroll := max(total-visible, 0)
	if m.checklistScroll > maxScroll {
		m.checklistScroll = maxScroll
	}
	if m.checklistScroll < 0 {
		m.checklistScroll = 0
	}
	start := m.checklistScroll
	end := min(start+visible, total)

	// Reserve 1 col for scrollbar when items overflow.
	itemWidth := width
	needsScroll := total > visible
	if needsScroll {
		itemWidth = max(width-1, 1)
	}

	lines := make([]string, 0, visible)
	for _, item := range m.checklist.Items[start:end] {
		marker := "○"
		markerStyle := m.styles.inactive
		switch item.Status {
		case contracts.TaskInProgress:
			marker, markerStyle = "◐", lipgloss.NewStyle().Foreground(everforest.Yellow)
		case contracts.TaskCompleted:
			marker, markerStyle = "✓", lipgloss.NewStyle().Foreground(everforest.Green)
		}
		text := item.Title
		if item.Description != "" {
			text += " — " + item.Description
		}
		if itemWidth <= lipgloss.Width(marker)+1 {
			lines = append(lines, markerStyle.Render(truncateLine(marker, itemWidth)))
			continue
		}
		text = truncateLine(text, itemWidth-lipgloss.Width(marker)-1)
		lines = append(lines, markerStyle.Render(marker)+" "+m.styles.muted.Render(text))
	}

	itemsBlock := strings.Join(lines, "\n")
	if needsScroll {
		itemsBlock = lipgloss.NewStyle().Width(itemWidth).Render(itemsBlock)
		pos := 0.0
		if maxScroll > 0 {
			pos = float64(m.checklistScroll) / float64(maxScroll)
		}
		vis := float64(visible) / float64(total)
		bar := scrollbar(visible, pos, vis, m.styles.scrollTrack, m.styles.scrollThumb)
		itemsBlock = lipgloss.JoinHorizontal(lipgloss.Top, itemsBlock, bar)
	}
	return heading + "\n" + itemsBlock
}

func (m *chatModel) composerView() string {
	if isLearningApproval(m.approval) {
		return ""
	}
	style := m.styles.composer
	if m.composerWaiting {
		style = m.styles.composerWaiting
	}
	box := fullWidth(style, m.width, m.composer.View())
	queued := m.queuedLabel()
	policy := ""
	pill := m.styles.policyPill
	if m.activePolicy != "" {
		policy = "HITL " + m.activePolicy
		switch {
		case m.policyFlash:
			pill = m.styles.policyPillFlash
		case m.isCustomPolicy():
			pill = m.styles.policyPillCustom
		}
	}
	if queued == "" && policy == "" {
		return box
	}
	edge := m.styles.composerEdge
	if m.composerWaiting {
		edge = m.styles.composerEdgeWait
	}
	return composerTopLabel(box, m.width, queued, policy, m.styles.queuePill, pill, edge)
}

// queuedLabel is how many prompts this client has sent that the session has not
// yet taken from its inbox. It is drawn as a count and a single-cell glyph: the
// session owns the queue, so a number is all a client can honestly say about it.
func (m *chatModel) queuedLabel() string {
	if m.pendingSends == nil {
		return ""
	}
	queued := m.pendingSends.Size()
	if queued == 0 {
		return ""
	}
	return fmt.Sprintf("%d ↥", queued)
}

// composerTopLabel replaces the top border of a rendered composer with one that
// carries the queued count near the left corner and the policy chip near the
// right. Lipgloss draws a plain border, so the line is rebuilt at the same
// width; only the first line is touched. A label that does not fit is dropped
// rather than crowding out the other.
func composerTopLabel(box string, width int, left, right string, leftStyle, rightStyle, edge lipgloss.Style) string {
	if width < 8 {
		return box
	}
	// Corners and the two dashes that close the right corner are the edge's own
	// room; the labels take what is left and the dashes are what remains.
	rightText, rightWidth := "", 0
	if right != "" {
		rightText = rightStyle.Render(xansi.Truncate(right, width-7, "…"))
		rightWidth = xansi.StringWidth(rightText)
	}
	leftText, leftWidth := "", 0
	if left != "" {
		leftText = leftStyle.Render(left)
		leftWidth = xansi.StringWidth(leftText)
	}
	dashes := width - 4 - rightWidth - leftWidth
	// Both chips carry their own padding, so each sits flush against a dash and
	// needs one dash of room to sit in; the left one is the one that goes
	// without.
	if leftText != "" && dashes < 2 {
		dashes += leftWidth
		leftText, leftWidth = "", 0
	}
	if dashes < 1 || (leftText == "" && rightText == "") {
		return box
	}
	head := "╭"
	top := edge.Render(head)
	if leftText != "" {
		top += edge.Render("─") + leftText
		dashes--
	}
	// Each edge run is styled on its own: a chip renders a reset sequence, so a
	// single style wrapped around the whole line stops applying after the first
	// chip and the dashes between the chips would lose the edge colour.
	top += edge.Render(strings.Repeat("─", dashes)) + rightText + edge.Render("──╮")
	if i := strings.IndexByte(box, '\n'); i >= 0 {
		return top + box[i:]
	}
	return top
}

func (m *chatModel) isCustomPolicy() bool {
	return m.activePolicy != "" && m.activePolicy != auditor.DefaultHITLPolicyName
}

// flashPolicy lights the policy chip for one moment after a switch. It returns
// a single tick rather than a repeating animation: the chip only has to catch
// the eye once.
func (m *chatModel) flashPolicy() tea.Cmd {
	m.policyFlash = true
	m.policyFlashID++
	id := m.policyFlashID
	return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return policyFlashMsg{id: id} })
}

func (m *chatModel) commandMenuView() string {
	return m.commandMenuViewForHeight(len(harnessCommands))
}

func (m *chatModel) commandMenuViewForHeight(height int) string {
	if !m.commandMenu {
		return ""
	}
	return renderCommandMenu(matchingCommands(m.composer.Value(), m.mcpPrompts, m.availableSkills), m.commandSelection, m.width, height, m.styles)
}

func (m *chatModel) updateCommandMenu() {
	matches := matchingCommands(m.composer.Value(), m.mcpPrompts, m.availableSkills)
	m.commandMenu = len(matches) > 0
	if m.commandSelection >= len(matches) {
		m.commandSelection = max(len(matches)-1, 0)
	}
}

func fullWidth(style lipgloss.Style, width int, content string) string {
	return style.Width(width).Render(content)
}

// refreshTranscript brings the viewport back in step with the transcript.
// follow pins the view to the newest output; otherwise the scroll position
// stays where the reader left it.
func (m *chatModel) refreshTranscript(follow bool) {
	if m.viewport.Width() <= 0 {
		return
	}
	if follow {
		m.followTranscript()
		return
	}
	m.syncTranscript()
}

func (m *chatModel) renderBlock(entry *block, width int, streaming bool) string {
	var content string
	switch entry.role {
	case "user":
		text := renderResourceBlocks(renderSkillReferences(renderFileReferences(entry.text)))
		// The markdown renderer colours its own text; painting the whole block
		// again would reset those colours at every span.
		content = renderChatMarker("●", m.styles.userMarker, lipgloss.NewStyle(), m.renderMarkdownMessage(text, max(width-2, 1)), width)
		if badges := m.renderImageBadges(entry.imageCount, "Image", m.styles.imageBadge); badges != "" {
			content += "\n" + strings.Repeat(" ", lipgloss.Width("●")+1) + badges
		}
		if recall := m.renderMemoryRecall(entry.recall, width); recall != "" {
			content += "\n" + recall
		}
		content = tintBlock(content, width, everforest.UserBg)
	case "assistant":
		text := entry.text
		if !streaming {
			text = m.renderMarkdown(text, max(width-2, 1))
		}
		content = renderChatMarker("●", m.styles.active, lipgloss.NewStyle(), text, width)
		if badges := m.renderImageBadges(entry.artifactCount, artifactBadgeLabel, m.styles.artifactBadge); badges != "" {
			content += "\n" + strings.Repeat(" ", lipgloss.Width("●")+1) + badges
		}
	case "thinking":
		text := entry.text
		if !streaming {
			text = m.renderThinkingMarkdown(text, max(width-2, 1))
		}
		content = renderChatMarker("◌", m.styles.muted, lipgloss.NewStyle(), text, width)
	case "error":
		content = m.styles.error.Width(width).Render("ERROR  " + entry.text)
	case "system":
		content = m.styles.system.Width(width).Render("· " + entry.text)
	case "event", "status":
		content = m.styles.event.Width(width).Render("◆ " + entry.text)
	case "compaction":
		content = m.styles.thinking.Width(width).Render("CONTEXT COMPACTED")
		if body := strings.Trim(m.renderThinkingMarkdown(entry.text, width), "\n"); body != "" {
			content += "\n" + body
		}
	case "skill":
		content = renderChatMarker("✦", m.styles.skill, m.styles.skill, entry.text, width)
	case "learning_job":
		content = m.renderLearningJob(entry.learningJob, width)
	case "brief":
		content = renderChatMarker(recallBrain, m.styles.recallIcon, m.styles.muted, fmt.Sprintf("project brief updated · rev %d", entry.briefRevision), width)
	case "eval":
		label, style := contracts.AcceptanceScriptPrefix+"failure]", m.styles.evalFailBadge
		if entry.evalPassed {
			label, style = contracts.AcceptanceScriptPrefix+"success]", m.styles.evalPassBadge
		}
		content = style.Render(xansi.Truncate(label, width, "…"))
		if !entry.evalPassed {
			if output := strings.TrimRight(entry.text, "\n"); output != "" {
				lines := strings.Split(lipgloss.Wrap(output, width, ""), "\n")
				for i := range lines {
					lines[i] = m.styles.error.Render(lines[i])
				}
				content += "\n" + strings.Join(lines, "\n")
			}
		}
	case "tool":
		content = m.renderToolBlock(entry, width)
	}
	return content
}

// blockIndent is the column a block's own text starts at on the lines after its
// first, where the renderers park it under the block's marker. The roles that
// render under a marker indent by the marker plus its gap; the ones that wrap
// their text without one start at the left edge.
//
// It is alignment the harness added, not anything the reader wrote, so a
// selection that reaches into it reads and copies from the first real cell.
func (m *chatModel) blockIndent(entry *block) int {
	switch entry.role {
	case "user", "assistant", "thinking", "skill":
		return lipgloss.Width("●") + 1
	case "tool":
		marker, _ := m.toolMarker(entry)
		return lipgloss.Width(marker) + 1
	default:
		return 0
	}
}

// renderToolBlock draws one tool call: the call's own preview, then whatever its
// result adds beneath it. The transcript keeps a single block per call — the
// marker carries the outcome, so a result never gets a block of its own.
func (m *chatModel) renderToolBlock(entry *block, width int) string {
	marker, markerStyle := m.toolMarker(entry)
	var content string
	switch {
	case entry.toolKind == "call" && entry.toolName == string(contracts.EditTool) && entry.toolArgs != "":
		content = renderEditDiffBlock(marker, markerStyle, m.styles, entry.toolArgs, width)
	case entry.toolKind == "call" && entry.toolName == string(contracts.WriteTool) && entry.toolArgs != "":
		content = renderWriteDiffBlock(marker, markerStyle, m.styles, entry.toolArgs, width)
	case entry.toolKind == "call" && entry.toolName == string(contracts.BashTool) && entry.toolArgs != "":
		content = renderBashCall(marker, markerStyle, m.styles, entry.toolArgs, width)
	default:
		content = renderToolMarker(marker, markerStyle, m.styles.tool, entry.toolName, entry.text, width)
	}
	return content + m.renderToolResult(entry, width)
}

// renderToolResult draws what a call produced, directly under it: the call is the
// request and its output follows. A call that failed writes its result in the
// failure colour, so a failure reads as one without a second pyramid saying so.
func (m *chatModel) renderToolResult(entry *block, width int) string {
	detail := strings.TrimRight(entry.toolDetail, "\n")
	if detail == "" {
		return ""
	}
	marker, _ := m.toolMarker(entry)
	indent := lipgloss.Width(marker) + 1
	style := m.styles.tool
	failed := entry.toolStatus != "" && entry.toolStatus != string(contracts.ToolExecutionSuccess)
	if failed {
		style = m.styles.error
	}
	var lines []string
	if isChildAgentTool(entry.toolName) {
		lines = strings.Split(m.renderChildMessage(detail, max(width-indent, 1), failed), "\n")
	} else if entry.toolName == string(contracts.LearnFromExperienceTool) || entry.toolName == string(contracts.ConcludeLearningsTool) {
		lines = m.renderLearningResult(detail, max(width-indent, 1), failed)
	} else {
		lines = strings.Split(lipgloss.Wrap(detail, max(width-indent, 1), ""), "\n")
		for i := range lines {
			lines[i] = style.Render(lines[i])
		}
	}
	for i := range lines {
		lines[i] = strings.Repeat(" ", indent) + lines[i]
	}
	return "\n" + strings.Join(lines, "\n")
}

// renderBashCall draws a bash call as the command it runs: the working directory
// and timeout it was given, then the script itself with the shell's prompt, lit
// by the bash lexer. The command is bash; the output is not — it is whatever the
// command printed — so the output stays plain text.
func renderBashCall(marker string, markerStyle lipgloss.Style, styles harnessStyles, args string, width int) string {
	var input struct {
		Command string `json:"command"`
		Workdir string `json:"workdir"`
		Timeout *int   `json:"timeout"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil || input.Command == "" {
		return renderToolMarker(marker, markerStyle, styles.tool, string(contracts.BashTool), prettyToolArguments(args), width)
	}
	const prompt = "$ "
	indent := lipgloss.Width(marker) + 1
	head := markerStyle.Render(marker) + " " + markerStyle.Bold(true).Render(string(contracts.BashTool))
	if input.Workdir != "" {
		head += styles.muted.Render("  cwd " + input.Workdir)
	}
	if input.Timeout != nil {
		head += styles.muted.Render(fmt.Sprintf("  timeout %ds", *input.Timeout))
	}
	// The script is wrapped short of the prompt it is drawn behind.
	return head + "\n" + indentBlock(bashCallScript(input.Command, max(width-indent-lipgloss.Width(prompt), 1), styles), indent)
}

// bashCallScript renders a command the way the approval pane renders it, with a
// prompt on the first line: the same script has to read the same wherever it is
// shown.
func bashCallScript(command string, width int, styles harnessStyles) string {
	prompt := styles.muted.Render("$ ")
	lines := strings.Split(renderApprovalScript(command, width, styles), "\n")
	lines[0] = prompt + lines[0]
	for i := 1; i < len(lines); i++ {
		lines[i] = strings.Repeat(" ", lipgloss.Width(prompt)) + lines[i]
	}
	return strings.Join(lines, "\n")
}

// indentBlock shifts every line of a rendered block right, so it hangs under the
// marker it belongs to.
func indentBlock(text string, indent int) string {
	pad := strings.Repeat(" ", indent)
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

// toolMarker is the pyramid a tool block carries. Its shape says which tool ran;
// its colour says how the call ended — green for one that worked, red for one
// that failed, neutral while it is still running.
func (m *chatModel) toolMarker(entry *block) (string, lipgloss.Style) {
	if isChildAgentTool(entry.toolName) {
		// A child agent keeps its own colour: which child this was stays readable
		// apart from which tool ran. A failure is still a failure.
		if entry.toolStatus != "" && entry.toolStatus != string(contracts.ToolExecutionSuccess) {
			return "↗", m.styles.error
		}
		return "↗", m.styles.agentSidecar
	}
	marker := "▲"
	switch {
	case contracts.IsMCPTool(entry.toolName):
		marker = "󰚥"
	case isMemoryTool(entry.toolName):
		marker = recallBrain
	case entry.toolName == string(contracts.WebSearchTool):
		marker = "⌖"
	case entry.toolName == string(contracts.WebFetchTool):
		marker = "⤓"
	}
	switch entry.toolStatus {
	case string(contracts.ToolExecutionSuccess):
		return marker, m.styles.active
	case "":
		return marker, m.styles.system
	default:
		return marker, m.styles.error
	}
}

func isReadOnlyAgent(kind contracts.AgentKind) bool {
	return kind == contracts.SidecarLoopAgent || kind == contracts.ExperienceLoopAgent
}

func isChildAgentTool(name string) bool {
	return name == string(contracts.DelegateSidecarLoopTool) || name == string(contracts.DelegateBackgroundSidecarLoopTool)
}

func renderChatMarker(marker string, markerStyle, bodyStyle lipgloss.Style, text string, width int) string {
	indent := lipgloss.Width(marker) + 1
	bodyWidth := max(width-indent, 1)
	lines := strings.Split(strings.Trim(lipgloss.Wrap(text, bodyWidth, ""), "\n"), "\n")
	for i := range lines {
		lines[i] = bodyStyle.Render(lines[i])
		if i == 0 {
			lines[i] = markerStyle.Render(marker) + " " + lines[i]
		} else {
			lines[i] = strings.Repeat(" ", indent) + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// renderToolMarker draws a marker, the name of what it marks when there is one,
// and the body under it: the body's first line rides the marker's line, and the
// rest are indented beneath it, wrapped to the width.
func renderToolMarker(marker string, markerStyle, bodyStyle lipgloss.Style, name, text string, width int) string {
	detail := strings.TrimSpace(text)
	if name != "" && (detail == name || strings.HasPrefix(detail, name+" ") || strings.HasPrefix(detail, name+"\n")) {
		detail = strings.TrimSpace(strings.TrimPrefix(detail, name))
	}
	diff := name == string(contracts.EditTool)
	body := strings.TrimSpace(name + " " + detail)
	indent := lipgloss.Width(marker) + 1
	lines := strings.Split(strings.Trim(lipgloss.Wrap(body, max(width-indent, 1), ""), "\n"), "\n")
	for i := range lines {
		if i == 0 {
			rest := strings.TrimPrefix(lines[i], name)
			lineStyle := bodyStyle
			if diff {
				lineStyle = diffLineStyle(bodyStyle, rest)
			}
			lines[i] = markerStyle.Render(marker) + " " + markerStyle.Bold(true).Render(name) + lineStyle.Render(rest)
			continue
		}
		lineStyle := bodyStyle
		if diff {
			lineStyle = diffLineStyle(bodyStyle, lines[i])
		}
		lines[i] = strings.Repeat(" ", indent) + lineStyle.Render(lines[i])
	}
	return strings.Join(lines, "\n")
}

func diffLineStyle(base lipgloss.Style, line string) lipgloss.Style {
	switch {
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff --git"):
		return base.Foreground(everforest.Aqua)
	case strings.HasPrefix(line, "@@"):
		return base.Foreground(everforest.Blue)
	case strings.HasPrefix(line, "+"):
		return base.Foreground(everforest.Green)
	case strings.HasPrefix(line, "-"):
		return base.Foreground(everforest.Red)
	}
	return base
}

type diffSegment struct {
	text string
	emph bool
	fg   color.Color
}

type diffRow struct {
	oldNum, newNum int
	marker         byte // ' ' context, '-' delete, '+' insert, '@' hunk header
	text           string
	segments       []diffSegment
}

// renderEditDiffBlock renders an edit tool call as a GitHub-style unified diff:
// two line-number gutters, a marker column, full-row red/green backgrounds, and
// word-level emphasis on the changed segments of paired lines.
func renderEditDiffBlock(marker string, markerStyle lipgloss.Style, styles harnessStyles, args string, width int) string {
	path, oldText, newText, replaceAll, ok := decodeEditArgs(args)
	if !ok {
		return renderToolMarker(marker, markerStyle, styles.tool, string(contracts.EditTool), prettyToolArguments(args), width)
	}
	rows := editDiffRows(path, oldText, newText)

	header := markerStyle.Render(marker) + " " + markerStyle.Bold(true).Render(string(contracts.EditTool)) + "  " + styles.tool.Render(path)
	if replaceAll {
		header += styles.muted.Render("  (every match)")
	}
	return renderDiffBlock(header, marker, rows, width, styles)
}

// renderWriteDiffBlock renders a write tool call as all-addition rows: new file
// contents shown with line numbers on the green insertion background.
func renderWriteDiffBlock(marker string, markerStyle lipgloss.Style, styles harnessStyles, args string, width int) string {
	path, content, ok := decodeWriteArgs(args)
	if !ok {
		return renderToolMarker(marker, markerStyle, styles.tool, string(contracts.WriteTool), prettyToolArguments(args), width)
	}
	lineCount, byteCount := 0, 0
	if content != "" {
		lineCount = strings.Count(content, "\n") + 1
	}
	byteCount = len([]byte(content))

	header := markerStyle.Render(marker) + " " + markerStyle.Bold(true).Render(string(contracts.WriteTool)) + "  " + styles.tool.Render(path) +
		styles.muted.Render(fmt.Sprintf("  (%d lines, %d bytes)", lineCount, byteCount))
	return renderDiffBlock(header, marker, writeDiffRows(path, content), width, styles)
}

func renderDiffBlock(header, marker string, rows []diffRow, width int, styles harnessStyles) string {
	indent := lipgloss.Width(marker) + 1
	oldWidth, newWidth := diffGutterWidths(rows)
	codeWidth := max(width-indent-diffGutterWidth(oldWidth, newWidth), 1)

	lines := []string{header}
	for _, row := range rows {
		for _, visual := range renderDiffRow(row, oldWidth, newWidth, codeWidth, styles) {
			lines = append(lines, strings.Repeat(" ", indent)+visual)
		}
	}
	return strings.Join(lines, "\n")
}

func decodeEditArgs(args string) (path, oldText, newText string, replaceAll, ok bool) {
	var input struct {
		Path       string  `json:"path"`
		OldString  *string `json:"old_string"`
		NewString  *string `json:"new_string"`
		ReplaceAll bool    `json:"replace_all"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return "", "", "", false, false
	}
	if input.OldString != nil {
		oldText = *input.OldString
	}
	if input.NewString != nil {
		newText = *input.NewString
	}
	return input.Path, oldText, newText, input.ReplaceAll, true
}

func decodeWriteArgs(args string) (path, content string, ok bool) {
	var input struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return "", "", false
	}
	if input.Content != nil {
		content = *input.Content
	}
	return input.Path, content, true
}

func editDiffRows(path, oldText, newText string) []diffRow {
	rows := parseUnifiedRows(stripDiffNoNewline(udiff.Unified("a/"+path, "b/"+path, oldText, newText)))
	emphasizeDiffRows(rows)
	applyDiffSyntax(rows, path, oldText, newText)
	return withoutPositions(rows)
}

// withoutPositions drops the hunk headers and the line numbers of a diff that
// was built from a snippet. The snippet is all the client has: the file it came
// from is on the server, so the numbers a snippet diff produces point at the
// snippet rather than at the file. A row without a position draws no gutter,
// because a wrong line number is worse than none. The syntax colours have
// already been taken from the numbered rows.
func withoutPositions(rows []diffRow) []diffRow {
	kept := make([]diffRow, 0, len(rows))
	for _, row := range rows {
		if row.marker == '@' {
			continue
		}
		row.oldNum, row.newNum = 0, 0
		kept = append(kept, row)
	}
	return kept
}

func writeDiffRows(path, content string) []diffRow {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	rows := make([]diffRow, 0, len(lines))
	for i, line := range lines {
		rows = append(rows, diffRow{newNum: i + 1, marker: '+', text: line})
	}
	applyDiffSyntax(rows, path, "", content)
	return rows
}

func applyDiffSyntax(rows []diffRow, path, oldText, newText string) {
	oldLines := highlightedSourceLines(path, oldText)
	newLines := highlightedSourceLines(path, newText)
	for i := range rows {
		var syntax []diffSegment
		switch rows[i].marker {
		case '-':
			syntax = sourceLine(oldLines, rows[i].oldNum)
		case '+', ' ':
			syntax = sourceLine(newLines, rows[i].newNum)
		}
		if len(syntax) > 0 {
			rows[i].segments = mergeDiffEmphasis(rows[i].segments, syntax)
		}
	}
}

func sourceLine(lines [][]diffSegment, number int) []diffSegment {
	if number <= 0 || number > len(lines) {
		return nil
	}
	return lines[number-1]
}

func highlightedSourceLines(path, source string) [][]diffSegment {
	lexer := lexers.Match(path)
	if lexer == nil {
		lexer = lexers.Analyse(source)
	}
	if lexer == nil {
		return nil
	}
	iterator, err := chroma.Coalesce(lexer).Tokenise(nil, source)
	if err != nil {
		return nil
	}
	lines := make([][]diffSegment, 1, strings.Count(source, "\n")+1)
	for token := iterator(); token != chroma.EOF; token = iterator() {
		parts := strings.Split(token.Value, "\n")
		for i, part := range parts {
			if part != "" {
				line := len(lines) - 1
				lines[line] = append(lines[line], diffSegment{text: part, fg: syntaxTokenColor(token.Type)})
			}
			if i < len(parts)-1 {
				lines = append(lines, nil)
			}
		}
	}
	return lines
}

func syntaxTokenColor(token chroma.TokenType) color.Color {
	switch {
	case token == chroma.NameBuiltin || token == chroma.NameBuiltinPseudo:
		return everforest.Aqua
	case token == chroma.NameFunction || token == chroma.NameFunctionMagic:
		return everforest.Green
	case token.InCategory(chroma.Comment):
		return everforest.Muted
	case token.InCategory(chroma.Keyword):
		return everforest.Purple
	case token.InSubCategory(chroma.LiteralString):
		return everforest.Green
	case token.InSubCategory(chroma.LiteralNumber):
		return everforest.Purple
	case token.InCategory(chroma.Operator):
		return everforest.Red
	case token.InCategory(chroma.Punctuation):
		return everforest.Muted
	default:
		return everforest.Text
	}
}

func mergeDiffEmphasis(emphasis, syntax []diffSegment) []diffSegment {
	if len(emphasis) == 0 {
		return syntax
	}
	flags := make([]bool, 0)
	for _, segment := range emphasis {
		for range segment.text {
			flags = append(flags, segment.emph)
		}
	}
	merged := make([]diffSegment, 0, len(syntax))
	position := 0
	for _, segment := range syntax {
		for _, r := range segment.text {
			emph := position < len(flags) && flags[position]
			position++
			if len(merged) > 0 && merged[len(merged)-1].emph == emph && sameColor(merged[len(merged)-1].fg, segment.fg) {
				merged[len(merged)-1].text += string(r)
			} else {
				merged = append(merged, diffSegment{text: string(r), emph: emph, fg: segment.fg})
			}
		}
	}
	return merged
}

func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func parseUnifiedRows(diff string) []diffRow {
	rows := make([]diffRow, 0)
	oldN, newN := 0, 0
	for line := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "@@"):
			oldN, newN = parseHunkHeader(line)
			rows = append(rows, diffRow{marker: '@', text: line})
		case strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
			continue
		case strings.HasPrefix(line, "-"):
			rows = append(rows, diffRow{oldNum: oldN, marker: '-', text: line[1:]})
			oldN++
		case strings.HasPrefix(line, "+"):
			rows = append(rows, diffRow{newNum: newN, marker: '+', text: line[1:]})
			newN++
		case strings.HasPrefix(line, " "):
			rows = append(rows, diffRow{oldNum: oldN, newNum: newN, marker: ' ', text: line[1:]})
			oldN++
			newN++
		}
	}
	return rows
}

func parseHunkHeader(line string) (int, int) {
	line = strings.TrimPrefix(line, "@@ ")
	if idx := strings.Index(line, " @@"); idx >= 0 {
		line = line[:idx]
	}
	parts := strings.Fields(line)
	if len(parts) != 2 {
		return 0, 0
	}
	return parseHunkRange(parts[0]), parseHunkRange(parts[1])
}

func parseHunkRange(field string) int {
	field = strings.TrimLeft(field, "-+")
	if idx := strings.IndexByte(field, ','); idx >= 0 {
		field = field[:idx]
	}
	n, _ := strconv.Atoi(field)
	return n
}

// diffGutterWidths returns the width of each line-number column. Both are zero
// when no row carries a position, which is what tells the renderer to draw no
// gutter at all.
func diffGutterWidths(rows []diffRow) (int, int) {
	oldWidth, newWidth := 0, 0
	for _, row := range rows {
		if row.oldNum > 0 {
			oldWidth = max(oldWidth, len(strconv.Itoa(row.oldNum)))
		}
		if row.newNum > 0 {
			newWidth = max(newWidth, len(strconv.Itoa(row.newNum)))
		}
	}
	return oldWidth, newWidth
}

// diffGutterWidth is how much of a row the gutter costs: two columns of numbers,
// the marker and the spaces between them, or just the marker and its space when
// no row carries a position.
func diffGutterWidth(oldWidth, newWidth int) int {
	if oldWidth == 0 && newWidth == 0 {
		return 2
	}
	return oldWidth + newWidth + 4
}

func emphasizeDiffRows(rows []diffRow) {
	for i := 0; i < len(rows); {
		if rows[i].marker != '-' {
			i++
			continue
		}
		delStart := i
		for i < len(rows) && rows[i].marker == '-' {
			i++
		}
		delEnd := i
		addStart := i
		for i < len(rows) && rows[i].marker == '+' {
			i++
		}
		addEnd := i

		pairs := min(delEnd-delStart, addEnd-addStart)
		for k := range pairs {
			oldSegments, newSegments := wordDiffSegments(rows[delStart+k].text, rows[addStart+k].text)
			rows[delStart+k].segments = oldSegments
			rows[addStart+k].segments = newSegments
		}
	}
}

func wordDiffSegments(oldLine, newLine string) ([]diffSegment, []diffSegment) {
	diffs := diffmatchpatch.New().DiffMain(oldLine, newLine, false)
	oldSegments := make([]diffSegment, 0, len(diffs))
	newSegments := make([]diffSegment, 0, len(diffs))
	for _, d := range diffs {
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			oldSegments = append(oldSegments, diffSegment{text: d.Text})
			newSegments = append(newSegments, diffSegment{text: d.Text})
		case diffmatchpatch.DiffDelete:
			oldSegments = append(oldSegments, diffSegment{text: d.Text, emph: true})
		case diffmatchpatch.DiffInsert:
			newSegments = append(newSegments, diffSegment{text: d.Text, emph: true})
		}
	}
	return oldSegments, newSegments
}

// renderDiffRow returns one rendered visual line per wrapped segment. Long
// source lines are wrapped to codeWidth so every visual line is exactly the
// same width; the gutter is only printed on the first visual line, and a row
// with no position in any file draws the marker alone.
func renderDiffRow(row diffRow, oldWidth, newWidth, codeWidth int, styles harnessStyles) []string {
	bg := everforest.Background
	emphFg := everforest.Text
	switch row.marker {
	case '-':
		bg, emphFg = everforest.DiffDeleteBg, everforest.Red
	case '+':
		bg, emphFg = everforest.DiffInsertBg, everforest.Green
	}
	gutterStyle := lipgloss.NewStyle().Foreground(everforest.Muted).Background(bg)
	visual := wrapDiffSegments(row, codeWidth)
	lines := make([]string, 0, len(visual))

	if oldWidth == 0 && newWidth == 0 {
		for i, segments := range visual {
			marker := string(row.marker)
			if i > 0 {
				marker = " "
			}
			lines = append(lines, gutterStyle.Render(marker+" ")+renderDiffSegments(segments, everforest.Text, emphFg, bg, codeWidth))
		}
		return lines
	}

	oldStr, newStr := "", ""
	if row.oldNum > 0 {
		oldStr = strconv.Itoa(row.oldNum)
	}
	if row.newNum > 0 {
		newStr = strconv.Itoa(row.newNum)
	}
	gutter := fmt.Sprintf("%*s %*s %c ", oldWidth, oldStr, newWidth, newStr, row.marker)
	blankGutter := gutterStyle.Render(strings.Repeat(" ", diffGutterWidth(oldWidth, newWidth)))

	for i, segments := range visual {
		g := gutter
		if i > 0 {
			g = blankGutter
		}
		lines = append(lines, gutterStyle.Render(g)+renderDiffSegments(segments, everforest.Text, emphFg, bg, codeWidth))
	}
	return lines
}

// wrapDiffSegments splits a row into visual lines no wider than width, keeping
// word-level emphasis intact across the wrap.
func wrapDiffSegments(row diffRow, width int) [][]diffSegment {
	if len(row.segments) == 0 {
		return wrapPlainSegment(row.text, width)
	}
	visual := make([][]diffSegment, 0, 1)
	current := make([]diffSegment, 0, len(row.segments))
	currentWidth := 0
	appendRune := func(r rune, emph bool, fg color.Color) {
		if len(current) > 0 && current[len(current)-1].emph == emph && sameColor(current[len(current)-1].fg, fg) {
			current[len(current)-1].text += string(r)
			return
		}
		current = append(current, diffSegment{text: string(r), emph: emph, fg: fg})
	}
	for _, segment := range row.segments {
		for _, r := range segment.text {
			runeWidth := lipgloss.Width(string(r))
			if currentWidth+runeWidth > width && currentWidth > 0 {
				visual = append(visual, current)
				current = make([]diffSegment, 0, len(row.segments))
				currentWidth = 0
			}
			appendRune(r, segment.emph, segment.fg)
			currentWidth += runeWidth
		}
	}
	if len(current) > 0 || len(visual) == 0 {
		visual = append(visual, current)
	}
	return visual
}

func wrapPlainSegment(text string, width int) [][]diffSegment {
	if text == "" {
		return [][]diffSegment{{{}}}
	}
	visual := make([][]diffSegment, 0, 1)
	var current strings.Builder
	currentWidth := 0
	for _, r := range text {
		runeWidth := lipgloss.Width(string(r))
		if currentWidth+runeWidth > width && currentWidth > 0 {
			visual = append(visual, []diffSegment{{text: current.String()}})
			current.Reset()
			currentWidth = 0
		}
		current.WriteRune(r)
		currentWidth += runeWidth
	}
	visual = append(visual, []diffSegment{{text: current.String()}})
	return visual
}

func renderDiffSegments(segments []diffSegment, fg, emphFg, bg color.Color, width int) string {
	base := lipgloss.NewStyle().Foreground(fg).Background(bg)
	emph := lipgloss.NewStyle().Foreground(emphFg).Background(bg).Bold(true)
	var b strings.Builder
	used := 0
	for _, segment := range segments {
		style := base
		switch {
		case segment.emph:
			style = emph
		case segment.fg != nil:
			style = lipgloss.NewStyle().Foreground(segment.fg).Background(bg)
		}
		b.WriteString(style.Render(segment.text))
		used += lipgloss.Width(segment.text)
	}
	if pad := width - used; pad > 0 {
		b.WriteString(base.Render(strings.Repeat(" ", pad)))
	}
	return b.String()
}

func (m *chatModel) renderMarkdown(markdown string, width int) string {
	return m.renderStyledMarkdown(markdown, width, everforestMarkdownStyle(), m.styles.assistant)
}

func (m *chatModel) renderThinkingMarkdown(markdown string, width int) string {
	return m.renderStyledMarkdown(markdown, width, everforestThinkingMarkdownStyle(), m.styles.thinking)
}

func (m *chatModel) renderStyledMarkdown(markdown string, width int, style ansi.StyleConfig, fallback lipgloss.Style) string {
	markdown = normalizeMarkdownMath(markdown)
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(style),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return fallback.Width(width).Render(markdown)
	}
	output, err := renderer.Render(markdown)
	if err != nil {
		return fallback.Width(width).Render(markdown)
	}
	return output
}

// renderMarkdownMessage draws a message that may open with a child agent's
// attribution line. That line is a header, so it takes a chip of its own, and
// the answer below it is markdown like any other message the reader gets.
func (m *chatModel) renderMarkdownMessage(text string, width int) string {
	if _, body, ok := splitChildAnswer(text); ok {
		failed := false
		if chip, _, ok := splitAcceptanceLine(body); ok {
			failed = strings.HasPrefix(chip, contracts.AcceptanceScriptPrefix+"failure")
		}
		return m.renderChildMessage(text, width, failed)
	}
	return trimBlankRows(m.renderMarkdown(text, width))
}

// renderChildMessage draws a child agent's result the same way whether it arrived
// as a tool result or as an inbox message: attribution chip, acceptance chip,
// then the answer (markdown on success, failure-coloured text on failure).
func (m *chatModel) renderChildMessage(text string, width int, failed bool) string {
	header, body, ok := splitChildAnswer(text)
	if !ok {
		if failed {
			return m.renderRedText(text, width)
		}
		return trimBlankRows(m.renderMarkdown(text, width))
	}

	rendered := m.styles.sidecarBadge.Render(xansi.Truncate(header, max(width-2, 1), "…"))
	if chip, rest, ok := splitAcceptanceLine(body); ok {
		rendered += "\n" + m.renderAcceptanceChip(chip, width)
		body = rest
	}
	if body != "" {
		if failed {
			rendered += "\n" + m.renderRedText(body, width)
		} else if answer := trimBlankRows(m.renderMarkdown(body, width)); answer != "" {
			rendered += "\n" + answer
		}
	}
	return rendered
}

func (m *chatModel) renderRedText(text string, width int) string {
	lines := strings.Split(lipgloss.Wrap(text, width, ""), "\n")
	for i := range lines {
		lines[i] = m.styles.error.Render(lines[i])
	}
	return strings.Join(lines, "\n")
}

func (m *chatModel) renderAcceptanceChip(line string, width int) string {
	style := m.styles.evalFailBadge
	if strings.HasPrefix(line, contracts.AcceptanceScriptPrefix+"success") {
		style = m.styles.evalPassBadge
	}
	return style.Render(xansi.Truncate(line, max(width-2, 1), "…"))
}

// trimBlankRows drops the empty rows a markdown renderer pads around a
// document, so a message that opens with a list starts on its first bullet.
func trimBlankRows(rendered string) string {
	lines := strings.Split(rendered, "\n")
	for len(lines) > 0 && strings.TrimSpace(xansi.Strip(lines[0])) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(xansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func splitChildAnswer(text string) (header, body string, ok bool) {
	first, rest, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(first, "["+string(contracts.SidecarLoopAgent)+" ") {
		return "", text, false
	}
	end := strings.IndexByte(first, ']')
	if end < 0 {
		return "", text, false
	}
	header = first[:end+1]
	body = strings.TrimSpace(first[end+1:])
	if rest = strings.TrimLeft(rest, "\n"); rest != "" {
		if body != "" {
			body += "\n"
		}
		body += rest
	}
	return header, body, true
}

// splitAcceptanceLine separates the acceptance-script chip from the text after
// it. A failed gate may carry its reason on the same line, so only the bracket
// becomes the chip.
func splitAcceptanceLine(text string) (line, rest string, ok bool) {
	first, tail, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(first, contracts.AcceptanceScriptPrefix) {
		return "", text, false
	}
	end := strings.IndexByte(first, ']')
	if end < 0 {
		return "", text, false
	}
	line = first[:end+1]
	rest = strings.TrimSpace(first[end+1:])
	if tail = strings.TrimLeft(tail, "\n"); tail != "" {
		if rest != "" {
			rest += "\n"
		}
		rest += tail
	}
	return line, rest, true
}

// spinnerFrames sweeps a bar up and down. Every frame is one cell wide and from
// the block family, so the sweep keeps its shape in any font that carries the
// rest of the UI, and it never reads as a status glyph.
var spinnerFrames = [...]string{"▁", "▃", "▄", "▅", "▆", "▇", "█", "▇", "▆", "▅", "▄", "▃", "▁"}

// spinnerFrame is the sweep position for a turn that began at start. The frames
// advance with the animation tick, so the sweep is as smooth as the redraw.
func spinnerFrame(start time.Time) string {
	return spinnerFrames[time.Since(start).Milliseconds()/spinnerFrameMillis%int64(len(spinnerFrames))]
}

// spinnerFrameMillis is how long one sweep frame holds. The animation tick is
// what actually advances it, so a shorter hold than the tick only wastes frames.
const spinnerFrameMillis = 200

func animationTickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return animationTickMsg{} })
}

func cancelArmTimeoutCmd(id uint64) tea.Cmd {
	return tea.Tick(cancelArmTimeout, func(time.Time) tea.Msg { return cancelArmTimeoutMsg{id: id} })
}

func (m *chatModel) applySessionAction(msg sessionActionedMsg) {
	if m.modal == nil || m.modal.kind != modalSessions {
		return
	}
	index := sessionOptionIndex(m.modal.options, msg.id)
	if index < 0 {
		return
	}

	if msg.action == "close" {
		if msg.id == m.session.ID {
			m.session = store.SessionMeta{}
			m.client.SetSession(uuid.Nil)
			m.reflow()
		}
		if !sessionConcluded(m.modal.options[index].sessionStatus) {
			m.modal.options[index].sessionStatus = contracts.SessionTombstone
		}
		if hidden := sessionOptionIndex(m.modal.sessionOptions, msg.id); hidden >= 0 {
			m.modal.sessionOptions[hidden].sessionStatus = m.modal.options[index].sessionStatus
		}
		return
	}

	// The deleted session may be the one this client is attached to, and the
	// server no longer has it: detach rather than let the next send fail.
	if msg.id == m.session.ID {
		m.session = store.SessionMeta{}
		m.client.SetSession(uuid.Nil)
		m.reflow()
	}
	if hidden := sessionOptionIndex(m.modal.sessionOptions, msg.id); hidden >= 0 {
		m.modal.sessionOptions = append(m.modal.sessionOptions[:hidden], m.modal.sessionOptions[hidden+1:]...)
	}
	m.modal.options = append(m.modal.options[:index], m.modal.options[index+1:]...)
	numberSessionOptions(m.modal.options)
	if m.modal.selected > index {
		m.modal.selected--
	}
	m.modal.selected = clamp(m.modal.selected, 0, len(m.modal.options)-1)
}

// sessionConcluded reports whether the session has ended, which is the group
// the contract calls "concluded states". Closing a session that ended keeps the
// conclusion it recorded, so the list does not change; one that has not ended
// records an inactive conclusion, which is the change worth showing.
func sessionConcluded(status contracts.SessionStatus) bool {
	switch status {
	case contracts.SessionCompleted, contracts.SessionMaxIterationExhausted, contracts.SessionTombstone:
		return true
	default:
		return false
	}
}

func (m *chatModel) showSessions(sessions []contracts.SessionSummary, required bool) {
	options := []modalOption{{label: "Start a new session", shortcut: 'n'}}
	byID := make(map[uuid.UUID]struct{}, len(sessions))
	children := make(map[uuid.UUID][]contracts.SessionSummary)
	for _, session := range sessions {
		byID[session.ID] = struct{}{}
		children[session.ParentID] = append(children[session.ParentID], session)
	}
	seen := make(map[uuid.UUID]struct{}, len(sessions))
	var addChildren func(uuid.UUID, string)
	addChildren = func(parent uuid.UUID, indent string) {
		for i, session := range children[parent] {
			if _, exists := seen[session.ID]; exists {
				continue
			}
			seen[session.ID] = struct{}{}
			status := session.Status
			if status == "" {
				status = contracts.SessionIdle
			}
			name := session.Name
			if name == "" {
				name = "Untitled session"
			}
			parts := []string{orModel(session.Model), humanTime(session.UpdatedAt)}
			if session.Cwd != "" {
				parts = append(parts, session.Cwd)
			}
			tree, detailTree, nextIndent := "", "", indent
			if parent != uuid.Nil {
				tree = indent + "├─ "
				detailTree = indent + "│  "
				nextIndent = indent + "│  "
				if i == len(children[parent])-1 {
					tree = indent + "└─ "
					detailTree = indent + "   "
					nextIndent = indent + "   "
				}
			}
			options = append(options, modalOption{
				label: name, tree: tree, detailTree: detailTree, detailParts: parts,
				session: session.ID, sessionStatus: status, sessionActive: session.Active, agentKind: session.AgentKind,
			})
			addChildren(session.ID, nextIndent)
		}
	}
	addChildren(uuid.Nil, "")
	for _, session := range sessions {
		if _, found := byID[session.ParentID]; !found && session.ParentID != uuid.Nil {
			addChildren(session.ParentID, "")
		}
	}
	numberSessionOptions(options)
	query := ""
	if m.modal != nil && m.modal.kind == modalSessions {
		query = m.modal.sessionQuery
	}
	m.modal = &modalModel{kind: modalSessions, options: options, sessionOptions: slices.Clone(options), required: required, sessionQuery: query}
	if query != "" {
		m.modal.filterSessions()
	}
}

// numberSessionOptions gives the new-session row its "n" and each session its
// number key. The list is renumbered after a row is deleted, so a number key
// always names the row it is shown against.
func numberSessionOptions(options []modalOption) {
	for i := range options {
		switch {
		case i == 0:
			options[i].shortcut = 'n'
		case i <= 9:
			options[i].shortcut = rune('0' + i)
		default:
			options[i].shortcut = 0
		}
	}
}

func (m *chatModel) showModels(models []glue.ListModelOutput, switching bool) {
	var options []modalOption
	for _, model := range models {
		options = append(options, modalOption{
			label:    fmt.Sprintf("%s (%s) @ %d", model.ModelName, model.ProviderName, model.ContextWindow),
			provider: model.ProviderName,
			model:    model.ModelID,
		})
	}
	if len(options) == 0 {
		m.showNotice("No models configured", "Add a provider and model to models.json, then restart the server.", false)
		return
	}
	m.modal = &modalModel{kind: modalModels, title: "Choose a model", body: "The model is applied to this session.", options: options, switching: switching}
}

func prettyToolArguments(arguments string) string {
	var decoded any
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		return arguments
	}
	formatted, err := json.MarshalIndent(decoded, "", "  ")
	if err != nil {
		return arguments
	}
	return string(formatted)
}

func numberedContent(content string) string {
	lines := strings.Split(content, "\n")
	width := len(fmt.Sprintf("%d", len(lines)))
	for i := range lines {
		lines[i] = fmt.Sprintf("%*d  %s", width, i+1, lines[i])
	}
	return strings.Join(lines, "\n")
}

func stripDiffNoNewline(diff string) string {
	lines := strings.Split(diff, "\n")
	filtered := lines[:0]
	for _, line := range lines {
		if strings.TrimSpace(line) == `\ No newline at end of file` {
			continue
		}
		filtered = append(filtered, line)
	}
	return strings.Join(filtered, "\n")
}

// toolCallPreview renders a decoded, readable body for a tool call in the
// transcript. The tool name is kept separate by the renderer, so the returned
// text never repeats it. Unknown tools fall back to pretty-printed arguments.
func toolCallPreview(name, arguments string) string {
	if isMemoryTool(name) {
		if preview, ok := memoryToolPreview(name, arguments); ok {
			return preview
		}
		return prettyToolArguments(arguments)
	}
	switch contracts.ToolType(name) {
	case contracts.DelegateSidecarLoopTool, contracts.DelegateBackgroundSidecarLoopTool:
		var args struct {
			AgentName string `json:"agent_name"`
			Task      string `json:"task"`
			Cwd       string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		if args.Cwd != "" {
			return args.AgentName + "\ncwd  " + args.Cwd + "\n" + args.Task
		}
		return args.AgentName + "\n" + args.Task
	case contracts.ReadTool:
		preview, ok := readToolCallPreview(arguments)
		if !ok {
			return prettyToolArguments(arguments)
		}
		return preview

	case contracts.BrowserClientsTool, contracts.BrowserNavigateTool, contracts.BrowserReadTool,
		contracts.BrowserActTool, contracts.BrowserScrollTool:
		preview, ok := browserToolPreview(contracts.ToolCall{Function: contracts.Function{Name: contracts.ToolType(name), Arguments: arguments}})
		if !ok {
			return prettyToolArguments(arguments)
		}
		return preview

	case contracts.GrepTool:
		var args struct {
			Path    string `json:"path"`
			Pattern string `json:"pattern"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		if args.Path == "" {
			return args.Pattern
		}
		return args.Pattern + "\npath  " + args.Path

	case contracts.GlobTool:
		var args struct {
			Pattern string `json:"pattern"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		return args.Pattern

	case contracts.ListTool:
		var args struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		if args.Path == "" {
			return "."
		}
		return args.Path

	case contracts.GitStatusTool:
		var args struct {
			Diffstat bool `json:"diffstat"`
			MaxFiles int  `json:"max_files"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		// The call is common with no arguments; an empty preview leaves the
		// transcript showing just the tool name instead of a bare "{}".
		var parts []string
		if args.Diffstat {
			parts = append(parts, "diffstat")
		}
		if args.MaxFiles > 0 {
			parts = append(parts, fmt.Sprintf("max_files=%d", args.MaxFiles))
		}
		return strings.Join(parts, "  ")

	case contracts.BashTool:
		var args struct {
			Command string `json:"command"`
			Workdir string `json:"workdir"`
			Timeout *int   `json:"timeout"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		var lines []string
		if args.Workdir != "" {
			lines = append(lines, "cwd  "+args.Workdir)
		} else if args.Timeout != nil {
			lines = append(lines, fmt.Sprintf("timeout  %ds", *args.Timeout))
		}
		lines = append(lines, "$ "+args.Command)
		return strings.Join(lines, "\n")

	case contracts.WriteTool:
		var args struct {
			Path    string  `json:"path"`
			Content *string `json:"content"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		content := "<missing content>"
		lineCount, byteCount := 0, 0
		if args.Content != nil {
			content = *args.Content
			byteCount = len([]byte(content))
			if content != "" {
				lineCount = strings.Count(content, "\n") + 1
			}
		}
		return fmt.Sprintf("→ %s  (%d lines, %d bytes)\n%s", args.Path, lineCount, byteCount, numberedContent(content))

	case contracts.EditTool:
		var args struct {
			Path       string  `json:"path"`
			OldString  *string `json:"old_string"`
			NewString  *string `json:"new_string"`
			ReplaceAll bool    `json:"replace_all"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		oldText, newText := "<missing old text>", "<missing new text>"
		if args.OldString != nil {
			oldText = *args.OldString
		}
		if args.NewString != nil {
			newText = *args.NewString
		}
		mode := ""
		if args.ReplaceAll {
			mode = " (every match)"
		}
		diff := udiff.Unified("a/"+args.Path, "b/"+args.Path, oldText, newText)
		diff = stripDiffNoNewline(diff)
		return fmt.Sprintf("diff --git a/%s b/%s%s\n%s", args.Path, args.Path, mode, strings.TrimRight(diff, "\n"))

	case contracts.WebFetchTool:
		var args struct {
			URL      string `json:"url"`
			MaxChars *int   `json:"max_chars"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		if args.MaxChars != nil {
			return fmt.Sprintf("%s  (max %d chars)", args.URL, *args.MaxChars)
		}
		return args.URL

	case contracts.WebSearchTool:
		var args struct {
			Query      string `json:"query"`
			Objective  string `json:"objective"`
			NumResults *int   `json:"num_results"`
		}
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return prettyToolArguments(arguments)
		}
		lines := []string{args.Query}
		if args.Objective != "" && args.Objective != args.Query {
			lines = append(lines, "objective  "+args.Objective)
		}
		if args.NumResults != nil {
			lines = append(lines, fmt.Sprintf("results  %d", *args.NumResults))
		}
		return strings.Join(lines, "\n")
	}

	return prettyToolArguments(arguments)
}

func readToolCallPreview(arguments string) (string, bool) {
	var args struct {
		Path     string `json:"path"`
		Offset   *int   `json:"offset"`
		Limit    *int   `json:"limit"`
		Metadata bool   `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(arguments), &args); err != nil {
		return "", false
	}
	switch {
	case args.Metadata:
		return args.Path + "  (metadata)", true
	case args.Offset != nil && args.Limit != nil:
		return fmt.Sprintf("%s  (lines %d-%d)", args.Path, *args.Offset, *args.Offset+*args.Limit-1), true
	case args.Offset != nil:
		return fmt.Sprintf("%s  (from line %d)", args.Path, *args.Offset), true
	case args.Limit != nil:
		return fmt.Sprintf("%s  (first %d lines)", args.Path, *args.Limit), true
	default:
		return args.Path, true
	}
}

func (m *chatModel) showTimeline(view *TimelineView) {
	rows := timelineTreeRows(view.Events)
	toolNames := timelineToolNames(view.Events)
	options := make([]modalOption, 0, len(rows))
	selected := 0
	for i := range rows {
		event := rows[i].event
		displays := timelineEventDisplays(event, toolNames)
		for displayIndex, display := range displays {
			isHeadRow := event.ID == view.Head && displayIndex == len(displays)-1
			tree, fork := rows[i].prefix, rows[i].fork
			if displayIndex > 0 {
				tree = rows[i].subprefix + strings.Repeat(" ", lipgloss.Width(timelineForkLabel(fork)))
				fork = ""
			}
			label := display.text
			if display.role == "user" {
				label = renderResourceBlocks(label)
			}
			options = append(options, modalOption{
				label:   label,
				role:    display.role,
				current: isHeadRow,
				tree:    tree,
				fork:    fork,
				event:   &event,
			})
			if isHeadRow {
				selected = len(options) - 1
			}
		}
	}
	if len(options) == 0 {
		m.showNotice("Timeline is empty", "There is no event to branch from yet.", false)
		return
	}
	m.modal = &modalModel{
		kind: modalTimeline, title: "Branch timeline",
		body:    "* marks the current event. ⎇ marks a fork.",
		options: options, selected: selected,
	}
}

func (m *chatModel) showNotice(title, body string, required bool) {
	m.modal = &modalModel{kind: modalNotice, title: title, body: body, required: required, options: []modalOption{{label: "OK", shortcut: 'o'}}}
}

func loadingModal(label, loading string) *modalModel {
	if loading == "" {
		loading = "Please wait..."
	}
	return &modalModel{kind: modalNotice, title: label, body: loading, required: true}
}

// isContentDelta reports whether an event carries a piece of the model's own
// output: the one kind of event that arrives token by token.
func isContentDelta(kind contracts.EventStreamKind) bool {
	return kind == contracts.DeltaContent || kind == contracts.DeltaReasoning
}

func (m *chatModel) appendDelta(kind contracts.EventStreamKind, text string) {
	role := "assistant"
	switch kind {
	case contracts.DeltaReasoning:
		role = "thinking"
	case contracts.EventProviderEvent:
		m.stopStreaming()
		role, text = "status", statusLabel(text)
	case contracts.EventCompactionExecuted:
		m.stopStreaming()
		role = "compaction"
	case contracts.EventManualCompactionTriggered, contracts.EventAutoCompactionTriggered:
		m.stopStreaming()
		role, text = "status", statusLabel(text)
	case contracts.EventToolCall:
		m.stopStreaming()
		m.appendToolEvent("call", text)
		return
	case contracts.EventToolResult:
		m.stopStreaming()
		m.appendToolEvent("result", text)
		return
	case contracts.EventSkillLoad:
		m.stopStreaming()
		m.blocks = append(m.blocks, block{role: "skill", text: text})
		return
	case contracts.EventToolTaskCheckList:
		// Checklist state is rendered in the header, never as transcript text.
		return
	}
	streaming := isContentDelta(kind)
	if streaming && m.streaming && m.streamingAt == len(m.blocks)-1 && m.blocks[m.streamingAt].role == role {
		entry := &m.blocks[len(m.blocks)-1]
		entry.text += text
		entry.renderedValid = false
		return
	}
	if role == "status" && len(m.blocks) > 0 && m.blocks[len(m.blocks)-1].role == role {
		entry := &m.blocks[len(m.blocks)-1]
		entry.text = text
		entry.renderedValid = false
		return
	}
	m.blocks = append(m.blocks, block{role: role, text: text})
	if streaming {
		// A new block takes over the stream: the one that was streaming is
		// complete, so it gets its markdown render.
		m.stopStreaming()
		m.streaming = true
		m.streamingAt = len(m.blocks) - 1
		m.turnTextBlock = m.streamingAt
	}
}

// stopStreaming ends the block in flight. A block is rendered as plain text
// while it streams — markdown waits for the whole message — so its cached
// render has to be dropped for the final pass.
func (m *chatModel) stopStreaming() {
	if !m.streaming {
		return
	}
	m.streaming = false
	if m.streamingAt >= 0 && m.streamingAt < len(m.blocks) {
		m.blocks[m.streamingAt].renderedValid = false
	}
}

// appendToolEvent adds a tool block and reports where it landed, or -1 when the
// event produced no block at all. A call is drawn from its arguments; a result
// that arrived without its call is drawn on its own, from the text it carries.
func (m *chatModel) appendToolEvent(kind, text string) int {
	name := ""
	if fields := strings.Fields(text); len(fields) > 0 {
		name = fields[0]
	}
	if isChecklistTool(name) {
		return -1
	}
	display, arguments := text, ""
	if kind == "call" {
		arguments = strings.TrimSpace(strings.TrimPrefix(text, name))
		display = toolCallPreview(name, arguments)
	}
	status, detail := "", ""
	if kind == "result" {
		display = ""
		if parsedName, parsedStatus, output, resultErr, ok := parseToolResultEvent(text); ok {
			name, status = parsedName, parsedStatus
			detail = toolResultDetail(name, status, output, resultErr)
		} else {
			status = string(contracts.ToolExecutionError)
			detail = text
		}
	}
	m.blocks = append(m.blocks, block{role: "tool", text: display, toolKind: kind, toolStatus: status, toolName: name, toolArgs: arguments, toolDetail: detail})
	return len(m.blocks) - 1
}

// applyToolResult folds a tool result into the block of the call it answers. A
// result whose call is not in the transcript — a timeline that does not reach
// back to it — stands alone, because something did run.
func (m *chatModel) applyToolResult(callID, name, status, output, resultErr string) {
	detail := toolResultDetail(name, status, output, resultErr)
	shown := displayStatus(name, status, output)
	if at, ok := m.toolCallBlocks[callID]; ok && at >= 0 && at < len(m.blocks) {
		entry := &m.blocks[at]
		if name != "" {
			entry.toolName = name
		}
		entry.toolStatus = shown
		entry.toolDetail = detail
		entry.renderedValid = false
		return
	}
	m.blocks = append(m.blocks, block{role: "tool", toolKind: "result", toolName: name, toolStatus: shown, toolDetail: detail})
}

func parseToolResultEvent(text string) (name, status, output, resultErr string, ok bool) {
	header, rest, hasOutput := strings.Cut(text, "\n")
	open := strings.Index(header, " [")
	if open <= 0 {
		return "", "", "", "", false
	}
	end := strings.IndexByte(header[open+2:], ']')
	if end < 0 {
		return "", "", "", "", false
	}
	end += open + 2
	name = header[:open]
	status = header[open+2 : end]
	if tail := strings.TrimSpace(header[end+1:]); strings.HasPrefix(tail, ":") {
		resultErr = strings.TrimSpace(strings.TrimPrefix(tail, ":"))
	}
	if hasOutput {
		output = rest
	}
	return name, status, output, resultErr, true
}

func (m *chatModel) appendError(err error) {
	m.blocks = append(m.blocks, block{role: "error", text: err.Error()})
}

func loadSessionCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		meta, err := client.LoadSession(ctx, id)
		if err != nil {
			return sessionLoadedMsg{err: err}
		}
		_, records, err := client.GetSession(ctx, id)
		if err != nil {
			return sessionLoadedMsg{err: err}
		}
		parentName := ""
		var parentAgentKind contracts.AgentKind
		if meta.ParentID != uuid.Nil {
			parentName, parentAgentKind, err = client.GetSessionIdentity(ctx, meta.ParentID)
		}
		return sessionLoadedMsg{output: meta, parentName: parentName, parentAgentKind: parentAgentKind, records: records, err: err}
	}
}

func listSessionsCmd(ctx context.Context, client Client) tea.Cmd {
	return func() tea.Msg {
		sessions, err := client.ListSessions(ctx)
		return sessionsListedMsg{sessions: sessions, err: err}
	}
}

// sessionIdentitiesCmd asks the engine who the given sessions are, without
// opening any of them: the stats page names the relatives it draws from the
// answer.
func sessionIdentitiesCmd(ctx context.Context, client Client, ids []uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		if len(ids) == 0 {
			return sessionIdentitiesMsg{}
		}
		sessions, err := client.GetSessionIdentities(ctx, ids)
		return sessionIdentitiesMsg{sessions: sessions, err: err}
	}
}

type projectMsg struct {
	project store.Project
	err     error
}

// projectCmd names the session's project for the stats page.
func projectCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		projects, err := client.ListProjects(ctx)
		if i := slices.IndexFunc(projects, func(p store.Project) bool { return p.ID == id }); i >= 0 {
			return projectMsg{project: projects[i]}
		}
		return projectMsg{err: err}
	}
}

// sessionActionedMsg reports the outcome of a close or a delete, named so the
// screen can say which one failed.
type sessionActionedMsg struct {
	action string
	id     uuid.UUID
	err    error
}

func closeSessionCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		return sessionActionedMsg{action: "close", id: id, err: client.CloseSession(ctx, id)}
	}
}

func deleteSessionCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		return sessionActionedMsg{action: "delete", id: id, err: client.DeleteSession(ctx, id)}
	}
}

func renameSessionCmd(ctx context.Context, client Client, id uuid.UUID, name string) tea.Cmd {
	return func() tea.Msg {
		meta, err := client.RenameSession(ctx, id, name)
		return renamedMsg{meta: meta, err: err}
	}
}

func setSessionPolicyCmd(ctx context.Context, client Client, policy string) tea.Cmd {
	return func() tea.Msg {
		output, err := client.SetSessionPolicy(ctx, policy)
		return policySetMsg{output: output, err: err}
	}
}

func listProvidersCmd(ctx context.Context, client Client, switching bool) tea.Cmd {
	return func() tea.Msg {
		providers, err := client.ListAllProviderModels(ctx)
		return providersListedMsg{providers: providers, switching: switching, err: err}
	}
}

func createSessionCmd(ctx context.Context, client Client, opts SessionCreateOptions) tea.Cmd {
	return func() tea.Msg {
		opts.Cwd, _ = os.Getwd()
		meta, err := client.CreateSession(ctx, opts)
		return sessionCreatedMsg{output: meta, err: err}
	}
}

func setModelCmd(ctx context.Context, client Client, provider, model string) tea.Cmd {
	return func() tea.Msg {
		output, err := client.SetSessionModel(ctx, provider, model)
		return modelSetMsg{output: output, err: err}
	}
}

func compactCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		meta, err := client.Compact(ctx)
		if err != nil {
			return compactedMsg{err: err}
		}
		_, records, err := client.GetSession(ctx, id)
		return compactedMsg{meta: meta, records: records, err: err}
	}
}

func renderMCPPromptCmd(ctx context.Context, client Client, id uuid.UUID, server, name string, arguments map[string]string) tea.Cmd {
	return func() tea.Msg {
		messages, err := client.RenderMCPPrompt(ctx, id, server, name, arguments)
		if err != nil {
			return mcpPromptRenderedMsg{err: err}
		}
		texts := make([]string, 0, len(messages))
		for _, message := range messages {
			texts = append(texts, message.Text())
		}
		return mcpPromptRenderedMsg{text: strings.Join(texts, "\n\n")}
	}
}

func resolveElicitationCmd(ctx context.Context, client Client, sessionID, reqID uuid.UUID, action string, content map[string]any) tea.Cmd {
	return func() tea.Msg {
		return elicitResolvedMsg{err: client.ResolveElicitation(ctx, sessionID, reqID, action, content)}
	}
}

func loadTimelineCmd(ctx context.Context, client Client, id uuid.UUID) tea.Cmd {
	return func() tea.Msg {
		view, err := client.GetTimeline(ctx, id)
		return timelineLoadedMsg{view: view, err: err}
	}
}

func selectBranchCmd(ctx context.Context, client Client, sessionID uuid.UUID, event TimelineEvent) tea.Cmd {
	return func() tea.Msg {
		checklist, err := client.SelectBranch(ctx, sessionID, event.ID)
		return branchSelectedMsg{event: event, checklist: checklist, err: err}
	}
}

// blocksFromRecords rebuilds a transcript from a saved timeline. A result is
// folded into the block of the call it answers, the same way the live stream
// folds it, so a resumed session reads exactly like the session that produced
// it.
func blocksFromRecords(records []store.Record) []block {
	var blocks []block
	callBlocks := make(map[string]int)
	skillCallIDs := make(map[string]struct{})
	toolCallNames := make(map[string]string)
	for _, record := range records {
		if record.Message == nil || record.Message.Role != "assistant" {
			continue
		}
		for _, call := range record.Message.ToolCalls {
			typename := string(call.Function.Name)
			toolCallNames[call.ID] = typename
			if isSkillTool(typename) {
				skillCallIDs[call.ID] = struct{}{}
			}
		}
	}
	for _, record := range records {
		switch record.Kind {
		case store.KindCompaction:
			if record.Compaction != nil {
				blocks = append(blocks, block{role: "compaction", text: record.Compaction.Summary})
			}
		case store.KindMessage:
			if record.Message == nil {
				continue
			}
			message := record.Message
			switch message.Role {
			case "user":
				// The eval feedback is what the sidecar model reads. The chip on
				// the graded answer already shows the same failure to the reader.
				if strings.HasPrefix(message.Text(), contracts.AcceptanceScriptPrefix+"failure] ") {
					continue
				}
				if message.ProjectBriefUpdate != nil {
					blocks = append(blocks, block{role: "brief", briefRevision: message.ProjectBriefUpdate.Revision})
					continue
				}
				if message.LearningJob != nil {
					blocks = append(blocks, block{role: "learning_job", learningJob: message.LearningJob})
					continue
				}
				blocks = append(blocks, block{role: "user", text: message.Text(), recall: message.MemoryRecall, imageCount: len(message.Images)})
			case "assistant":
				if message.ReasoningContent != "" {
					blocks = append(blocks, block{role: "thinking", text: message.ReasoningContent})
				}
				if message.Text() != "" || message.HasArtifacts() {
					blocks = append(blocks, block{role: "assistant", text: message.Text(), artifactCount: len(message.Artifacts), artifacts: message.Artifacts})
				}
				if message.Eval != nil {
					blocks = append(blocks, block{role: "eval", evalPassed: message.Eval.Passed, text: message.Eval.Output})
				}
				for _, call := range message.ToolCalls {
					toolName := string(call.Function.Name)
					if isSkillTool(toolName) {
						blocks = append(blocks, block{role: "skill", text: "Skill loaded: " + skillNameFromCall(call)})
						continue
					}
					if isChecklistTool(toolName) {
						continue
					}
					callBlocks[call.ID] = len(blocks)
					blocks = append(blocks, block{role: "tool", text: toolCallPreview(toolName, call.Function.Arguments), toolKind: "call", toolName: toolName, toolArgs: call.Function.Arguments})
				}
			case "tool":
				toolName := toolCallNames[message.ToolCallID]
				if _, skill := skillCallIDs[message.ToolCallID]; skill || isChecklistTool(toolName) {
					continue
				}
				status := string(message.Status)
				if status == "" {
					status = string(contracts.ToolExecutionSuccess)
				}
				result := block{
					role:       "tool",
					toolKind:   "result",
					toolName:   toolName,
					toolStatus: displayStatus(toolName, status, message.Text()),
					toolDetail: toolResultDetail(toolName, status, message.Text(), ""),
				}
				if index, ok := callBlocks[message.ToolCallID]; ok {
					blocks[index].toolStatus = result.toolStatus
					blocks[index].toolDetail = result.toolDetail
					continue
				}
				blocks = append(blocks, result)
			}
		}
	}
	return blocks
}

func skillNameFromCall(call contracts.ToolCall) string {
	var args struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args.Name != "" {
		return args.Name
	}
	return string(contracts.ReadSkillTool)
}

func isSkillTool(name string) bool { return name == string(contracts.ReadSkillTool) }

func isChecklistTool(name string) bool { return name == string(contracts.TaskChecklistTool) }

// decodeTaskChecklist decodes a task checklist state. Unknown fields are
// rejected: without that any tool result that happens to be a JSON object — a
// bash result is the common case — unmarshals into an empty state and reads as
// a checklist update.
func decodeTaskChecklist(text string) (contracts.TaskChecklistState, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	var state contracts.TaskChecklistState
	if err := decoder.Decode(&state); err != nil {
		return contracts.TaskChecklistState{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return contracts.TaskChecklistState{}, errors.New("checklist state must contain one JSON object")
	}
	return state, nil
}

func taskChecklistFromRecords(records []store.Record) contracts.TaskChecklistState {
	state := contracts.TaskChecklistState{}
	toolNames := make(map[string]string)
	for _, record := range records {
		if record.Message != nil && record.Message.Role == "assistant" {
			for _, call := range record.Message.ToolCalls {
				toolNames[call.ID] = string(call.Function.Name)
			}
		}
	}
	for _, record := range records {
		if record.Compaction != nil && record.Compaction.TaskChecklist != nil {
			state = *record.Compaction.TaskChecklist
		}
		if record.Message != nil && record.Message.Role == "tool" && isChecklistTool(toolNames[record.Message.ToolCallID]) {
			if next, err := decodeTaskChecklist(record.Message.Text()); err == nil {
				state = next
			}
		}
	}
	return state
}

func truncateLine(value string, width int) string {
	if width < 2 || lipgloss.Width(value) <= width {
		return value
	}
	runes := []rune(value)
	return string(runes[:min(len(runes), width-1)]) + "…"
}

func toolCallDisplay(call contracts.ToolCall) string {
	if call.Function.Arguments == "" {
		return string(call.Function.Name)
	}
	return string(call.Function.Name) + " " + call.Function.Arguments
}

// toolResultDetail is what a tool's result adds beneath its call. The marker
// already says how the call ended, so the status is never repeated here.
//
// The tools whose result is the work show it: bash shows its exit code and
// output, a sidecar shows what it answered. Everything else reports itself
// through the marker alone — a file change is already drawn in the call's own
// preview, and a search or a read has nothing to add to it. Anything that failed
// says why, whatever it is.
func toolResultDetail(name, status, output, resultErr string) string {
	if resultErr != "" {
		return resultErr
	}
	if status != "" && status != string(contracts.ToolExecutionSuccess) {
		return output
	}
	switch contracts.ToolType(name) {
	case contracts.BashTool:
		return bashResultBody(output)
	case contracts.DelegateSidecarLoopTool, contracts.DelegateBackgroundSidecarLoopTool:
		return strings.TrimRight(output, "\n")
	case contracts.LearnFromExperienceTool, contracts.ConcludeLearningsTool:
		return learningResultDetail(name, output)
	}
	return ""
}

// bashResultBody is a bash result without its status: the exit code, the flags
// worth knowing, then the output itself.
func bashResultBody(output string) string {
	var result struct {
		ExitCode  int    `json:"exit_code"`
		Output    string `json:"output"`
		Truncated bool   `json:"truncated"`
		TimedOut  bool   `json:"timed_out"`
	}
	if json.Unmarshal([]byte(output), &result) != nil {
		return strings.TrimRight(output, "\n")
	}
	summary := fmt.Sprintf("exit %d", result.ExitCode)
	if result.TimedOut {
		summary += " · timed out"
	}
	if result.Truncated {
		summary += " · output truncated"
	}
	if body := strings.TrimRight(result.Output, "\n"); body != "" {
		return summary + "\n" + body
	}
	return summary
}

// displayStatus is the status the transcript colours a call by. A bash command
// that exited nonzero is shown as failed even though the tool itself ran: the
// exit code is the failure the reader is looking for.
func displayStatus(name, status, output string) string {
	if contracts.ToolType(name) != contracts.BashTool || status != string(contracts.ToolExecutionSuccess) {
		return status
	}
	var result struct {
		ExitCode int `json:"exit_code"`
	}
	if json.Unmarshal([]byte(output), &result) == nil && result.ExitCode != 0 {
		return string(contracts.ToolExecutionError)
	}
	return status
}

type timelineTreeRow struct {
	event     TimelineEvent
	prefix    string
	subprefix string
	fork      string
}

func timelineTreeRows(events []TimelineEvent) []timelineTreeRow {
	children := make(map[uuid.UUID][]TimelineEvent, len(events))
	for _, event := range events {
		children[event.ParentID] = append(children[event.ParentID], event)
	}
	for parent := range children {
		sort.SliceStable(children[parent], func(i, j int) bool {
			a, b := children[parent][i], children[parent][j]
			if (a.BranchFrom != nil) != (b.BranchFrom != nil) {
				return a.BranchFrom != nil
			}
			return a.ID.String() < b.ID.String()
		})
	}
	rows := make([]timelineTreeRow, 0, len(events))
	seen := make(map[uuid.UUID]struct{}, len(events))
	var visitEvent func(TimelineEvent, string, string, string, string)
	visitEvent = func(event TimelineEvent, indent, marker, continuationIndent, fork string) {
		if _, exists := seen[event.ID]; exists {
			return
		}
		seen[event.ID] = struct{}{}
		rows = append(rows, timelineTreeRow{
			event: event, prefix: indent + marker,
			subprefix: indent + timelineSubrowMarker(marker), fork: fork,
		})

		next := children[event.ID]
		if len(next) == 1 {
			visitEvent(next[0], continuationIndent, "│ ", continuationIndent, "")
			return
		}
		for i, child := range next {
			last := i == len(next)-1
			childMarker, guide := "├─ ", "│  "
			if last {
				childMarker, guide = "└─ ", "   "
			}
			fork := "original"
			if child.BranchFrom != nil {
				fork = "branch"
			}
			visitEvent(child, continuationIndent, childMarker, continuationIndent+guide, fork)
		}
	}
	rootEvents := children[uuid.Nil]
	for i, event := range rootEvents {
		if len(rootEvents) == 1 {
			visitEvent(event, "", "● ", "", "")
			continue
		}
		last := i == len(rootEvents)-1
		marker, guide := "├─ ", "│  "
		if last {
			marker, guide = "└─ ", "   "
		}
		visitEvent(event, "", marker, guide, "")
	}
	for _, event := range events {
		if _, exists := seen[event.ID]; !exists {
			visitEvent(event, "", "● ", "", "")
		}
	}
	return rows
}

func timelineSubrowMarker(marker string) string {
	switch marker {
	case "● ", "│ ":
		return "│ "
	case "├─ ":
		return "│  "
	case "└─ ":
		return "   "
	default:
		return strings.Repeat(" ", lipgloss.Width(marker))
	}
}

type timelineDisplay struct {
	role string
	text string
}

// timelineToolNames maps a tool call id to the tool that made it, so a tool
// result is classified by the call it answers rather than by its payload.
func timelineToolNames(events []TimelineEvent) map[string]string {
	names := make(map[string]string)
	for _, event := range events {
		if event.Record == nil || event.Record.Message == nil || event.Record.Message.Role != "assistant" {
			continue
		}
		for _, call := range event.Record.Message.ToolCalls {
			names[call.ID] = string(call.Function.Name)
		}
	}
	return names
}

func timelineEventDisplays(event TimelineEvent, toolNames map[string]string) []timelineDisplay {
	if event.Record == nil {
		return previewDisplays(event.Preview)
	}
	if event.Record.Message != nil {
		message := event.Record.Message
		if message.Role == "user" {
			// Decoded before timelineLine's cut: a resource body is usually
			// longer than the limit, which would drop the close tag and leave
			// the block as raw text in the row.
			return []timelineDisplay{{role: "user", text: timelineLine(renderResourceBlocks(message.Text()))}}
		}
		if message.Role == "tool" {
			if isChecklistTool(toolNames[message.ToolCallID]) {
				if _, err := decodeTaskChecklist(message.Text()); err != nil {
					return nil
				}
				return []timelineDisplay{{role: "event", text: "task checklist updated"}}
			}
			return []timelineDisplay{{role: "tool_result", text: timelineLine(message.Text())}}
		}
		displays := make([]timelineDisplay, 0, 2+len(message.ToolCalls))
		if message.ReasoningContent != "" {
			displays = append(displays, timelineDisplay{role: "thinking", text: timelineLine(message.ReasoningContent)})
		}
		if message.Text() != "" {
			displays = append(displays, timelineDisplay{role: "assistant", text: timelineLine(message.Text())})
		}
		for _, call := range message.ToolCalls {
			toolName := string(call.Function.Name)
			if isSkillTool(toolName) {
				displays = append(displays, timelineDisplay{role: "skill", text: skillNameFromCall(call)})
				continue
			}
			if isChecklistTool(toolName) {
				continue
			}
			displays = append(displays, timelineDisplay{role: "tool_call", text: timelineLine(toolCallDisplay(call))})
		}
		if len(displays) == 0 {
			displays = append(displays, timelineDisplay{role: "assistant", text: "empty response"})
		}
		return displays
	}
	if event.Record.Compaction != nil {
		return []timelineDisplay{{role: "assistant", text: "context compacted: " + timelineLine(event.Record.Compaction.Summary)}}
	}
	text := timelineLine(event.Record.Text)
	if text == "" {
		text = strings.ReplaceAll(string(event.Kind), "_", " ")
	}
	return []timelineDisplay{{role: "assistant", text: text}}
}

func previewDisplays(preview *store.EventPreview) []timelineDisplay {
	if preview == nil {
		return []timelineDisplay{{role: "assistant", text: "content unavailable"}}
	}
	role := preview.Role
	if role == "" {
		role = "assistant"
	}
	badges := make([]string, 0, 2)
	if preview.ImageCount > 0 {
		badges = append(badges, imageBadgeText(preview.ImageCount, "Image"))
	}
	if preview.ArtifactCount > 0 {
		badges = append(badges, imageBadgeText(preview.ArtifactCount, artifactBadgeLabel))
	}
	text := preview.Text
	if text == "" && len(badges) == 0 {
		text = "content unavailable"
	}
	text = strings.TrimSpace(text + " " + strings.Join(badges, " "))
	return []timelineDisplay{{role: role, text: text}}
}

func imageBadgeText(count int, label string) string {
	badges := make([]string, 0, count)
	for i := range count {
		badges = append(badges, fmt.Sprintf("[%s %d]", label, i+1))
	}
	return strings.Join(badges, " ")
}

func singleLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// timelineTextLimit bounds one timeline display. A row is truncated to the
// terminal width anyway, so a write or edit preview — which can carry a whole
// file — never needs to become a multi-kilobyte label.
const timelineTextLimit = 400

// timelineLine collapses whitespace and stops after timelineTextLimit runes. It
// stops as it scans, unlike singleLine, so a huge preview is never flattened in
// full just to be cut down.
func timelineLine(value string) string {
	var b strings.Builder
	space := false
	count := 0
	for _, r := range value {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && count > 0 {
			b.WriteByte(' ')
			count++
		}
		space = false
		b.WriteRune(r)
		count++
		if count >= timelineTextLimit {
			b.WriteString("…")
			break
		}
	}
	return b.String()
}

func branchSelectionLabel(event TimelineEvent) string {
	preview := string(event.Kind)
	if event.Record != nil {
		if event.Record.Message != nil {
			preview = event.Record.Message.Text()
		} else if event.Record.Text != "" {
			preview = event.Record.Text
		}
	}
	preview = strings.ReplaceAll(preview, "\n", " ")
	return fmt.Sprintf("Branch selected at %q", preview)
}
