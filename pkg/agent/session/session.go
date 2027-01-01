package session

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/actuators"
	"github.com/dipankardas011/infai/pkg/agent/agent"
	"github.com/dipankardas011/infai/pkg/agent/auditor"
	"github.com/dipankardas011/infai/pkg/agent/browser"
	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/delegate"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/evals"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/models"
	"github.com/dipankardas011/infai/pkg/agent/prompts"
	"github.com/dipankardas011/infai/pkg/agent/report"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/agent/vision"
	"github.com/google/uuid"
)

type InfaiAgentSession struct {
	l  *slog.Logger
	mu sync.Mutex

	// Lifecycle: derived from the engine's context, ended by Close or by a
	// fatal persistence error.
	ctx       context.Context
	cancel    context.CancelCauseFunc
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeDone chan struct{}

	// Durable state: the on-disk timeline and its lightweight session index.
	meta     store.SessionMeta
	timeline *store.Timeline
	store    *store.SessionStore

	// Session state visible to joined clients. status mirrors the status the
	// agent reports for itself; the session's own operations (compacting,
	// switching branches, waiting on approval) set it directly, and every one
	// of them runs while the agent cannot report a status of its own.
	// activeTimeline holds only messages already committed to the timeline,
	// inFlight holds the events of the generation still in progress, and the
	// two together are everything a joining client needs to render the session.
	status         contracts.SessionStatus
	fatalErr       error
	inFlight       []contracts.EventStream
	activeTimeline []contracts.ChatMessage

	// Decisions the session is waiting on: a user cancellation, a tool
	// approval from the user, or the agent adopting a branch point on its next
	// write. The agent is the sole receiver of userCancellation.
	userCancellation             chan struct{}
	pendingApproval              *pendingApproval
	pendingElicitation           *pendingElicitation
	pendingBranchParent          uuid.UUID
	pendingBackgroundSidecarLoop map[uuid.UUID]string
	heldLearning                 memory.HeldLearning

	// The principal agent and the model it runs on.
	agent *agent.Agent
	model contracts.InfaiModelAdaptor

	// MessageBroker for AgentMessage as Inputs from external sys
	agentMailbox *contracts.AgentMailbox

	// Capabilities the agent runs with.
	hitlPolicy      *auditor.HITLPolicy
	availableTools  []contracts.Tool
	availableSkills []contracts.Skill
	fileManager     *actuators.FileManager
	mcpManager      *actuators.MCPManager
	browser         *browser.Session
	skillRegistry   *memory.SkillRegistry
	taskChecklist   *memory.TaskChecklist

	// for experience_loop
	stager              *memory.Stager
	reportedObservation string

	// Observation: the agent's live events and the clients joined to them.
	eventBus    chan contracts.EventStream
	subscribers map[*subscriber]struct{}

	// Peer messaging, carried but not yet consumed.
	aeComms *comms.ISACChannel
}

type pendingApproval struct {
	request  contracts.ApprovalRequest
	decision chan contracts.ApprovalConclusion
}

const userCanceledApprovalReason = "user canceled"

func NewSession(
	engineCtx context.Context,
	id uuid.UUID,
	name string,
	kind contracts.AgentKind,
	projectID uuid.UUID,
	cwd string,
	chosenModel contracts.ProvisionedModel,
	sessionStore *store.SessionStore,
	aeComms *comms.ISACChannel,
	l *slog.Logger,
	opts ...SessionOption,
) (*InfaiAgentSession, error) {
	config := collectSessionOptions(opts)
	var firstMessage *contracts.ChatMessage
	var acceptanceScript *string
	var maxTurns *uint64
	var learningMode contracts.LearningMode
	var evalFunc func(context.Context) error

	switch kind {
	case contracts.ExperienceLoopAgent:
		loop := config.experienceLoop
		if loop == nil {
			return nil, fmt.Errorf("%s sessions need WithExperienceLoop", kind)
		}
		firstMessage = &contracts.ChatMessage{Role: "user", LearningJob: &loop.job}
		maxTurns = &loop.maxTurns
		learningMode = loop.job.Report.Mode
		stager := memory.NewExperienceLoopStager()
		loop.stager = stager
		evalFunc = func(context.Context) error {
			if stager.Concluded() {
				return nil
			}
			return fmt.Errorf("the learning job is not concluded: call %s", contracts.ConcludeLearningsTool)
		}

	case contracts.SidecarLoopAgent, contracts.SingleLoopAgent:
		loop := config.sidecarLoop
		switch {
		case loop == nil:
			return nil, fmt.Errorf("%s sessions need WithSidecarLoop", kind)

		case strings.TrimSpace(loop.task) == "":
			return nil, fmt.Errorf("%s sessions need a task", kind)

		case strings.TrimSpace(loop.acceptanceScript) == "":
			return nil, fmt.Errorf("%s sessions need an acceptance script", kind)
		}

		task := contracts.NewUserMessage(loop.task)
		firstMessage = &task
		acceptanceScript, maxTurns = &loop.acceptanceScript, &loop.maxTurns
		evalFunc = evals.NewEvalScriptHandler(cwd, loop.acceptanceScript)

	default:
		if config.sidecarLoop != nil {
			return nil, fmt.Errorf("%s sessions take no loop option", kind)
		}
	}

	hitlPolicy, err := hitlPolicyFor(kind, learningMode, config)
	if err != nil {
		return nil, err
	}

	model, err := models.ProvisionModelClient(chosenModel, cwd, id)
	if err != nil {
		return nil, err
	}

	agentMailbox := contracts.NewAgentMailboxForSession()
	agentMailbox.AllowFilling()
	agentMailbox.AllowDraining()

	if firstMessage != nil {
		if err := agentMailbox.SendMessage(engineCtx, *firstMessage); err != nil {
			return nil, err
		}
		agentMailbox.PreventFilling()
	}

	now := time.Now().UTC()
	meta := store.SessionMeta{
		ID:             id,
		ParentID:       config.parentID,
		Name:           name,
		Provider:       model.GetModelSpecs().ProviderName(),
		Model:          model.GetModelSpecs().Model().Id,
		Cwd:            cwd,
		ProjectID:      projectID,
		CreatedAt:      now,
		UpdatedAt:      now,
		AgentKind:      kind,
		LearningMode:   learningMode,
		EvalBashScript: acceptanceScript,
		MaxTurns:       maxTurns,
	}
	if err := sessionStore.SaveMeta(meta); err != nil {
		return nil, err
	}
	timeline, err := sessionStore.LoadSessionTimelineClient(id)
	if err != nil {
		return nil, err
	}

	sess, err := newRuntimeSession(engineCtx, l, runtimeParts{
		model:          model,
		meta:           meta,
		timeline:       timeline,
		sessionStore:   sessionStore,
		mailbox:        agentMailbox,
		aeComms:        aeComms,
		hitlPolicy:     hitlPolicy,
		evalFunc:       evalFunc,
		sessionOptions: config,
	})
	if err != nil {
		_ = timeline.Close()
		return nil, err
	}
	return sess, nil
}

func NewResumedSession(
	engineCtx context.Context,
	meta store.SessionMeta,
	history []contracts.ChatMessage,
	timeline *store.Timeline,
	chosenModel contracts.ProvisionedModel,
	sessionStore *store.SessionStore,
	aeComms *comms.ISACChannel,
	l *slog.Logger,
	opts ...SessionOption,
) (*InfaiAgentSession, error) {
	config := collectSessionOptions(opts)
	hitlPolicy, err := hitlPolicyFor(meta.AgentKind, meta.LearningMode, config)
	if err != nil {
		return nil, err
	}

	var provisionOpts []models.ProvisionOption
	if meta.ClaudeCLIMeta != nil {
		provisionOpts = append(provisionOpts, models.WithSessionClaudeCLIMeta(meta.ClaudeCLIMeta))
	}
	model, err := models.ProvisionModelClient(chosenModel, meta.Cwd, meta.ID, provisionOpts...)
	if err != nil {
		return nil, err
	}
	agentMailbox := contracts.NewAgentMailboxForSession()
	agentMailbox.AllowFilling()
	agentMailbox.AllowDraining()

	var evalFunc func(context.Context) error

	switch meta.AgentKind {
	case contracts.ExperienceLoopAgent:
		agentMailbox.PreventFilling()
	case contracts.SidecarLoopAgent, contracts.SingleLoopAgent:
		agentMailbox.PreventFilling()

		if meta.EvalBashScript != nil {
			evalFunc = evals.NewEvalScriptHandler(meta.Cwd, *meta.EvalBashScript)
		}
	}

	return newRuntimeSession(engineCtx, l, runtimeParts{
		model:          model,
		meta:           meta,
		history:        history,
		timeline:       timeline,
		sessionStore:   sessionStore,
		mailbox:        agentMailbox,
		aeComms:        aeComms,
		hitlPolicy:     hitlPolicy,
		evalFunc:       evalFunc,
		sessionOptions: config,
	})
}

type runtimeParts struct {
	model          contracts.InfaiModelAdaptor
	meta           store.SessionMeta
	history        []contracts.ChatMessage
	timeline       *store.Timeline
	sessionStore   *store.SessionStore
	mailbox        *contracts.AgentMailbox
	aeComms        *comms.ISACChannel
	hitlPolicy     *auditor.HITLPolicy
	evalFunc       func(context.Context) error
	sessionOptions sessionOptions
}

func newRuntimeSession(engineCtx context.Context, l *slog.Logger, parts runtimeParts) (*InfaiAgentSession, error) {
	if engineCtx == nil {
		return nil, errors.New("session: engine context is required")
	}
	status := contracts.SessionIdle
	concluded := false

	if conclusion := parts.meta.Conclusion; conclusion != nil && contracts.IsInConcludedState(parts.meta.AgentKind, conclusion.Status) {
		status = conclusion.Status
		concluded = true
	}

	ctx, cancel := context.WithCancelCause(engineCtx)
	s := &InfaiAgentSession{
		l:                            l,
		ctx:                          ctx,
		cancel:                       cancel,
		closeDone:                    make(chan struct{}),
		userCancellation:             make(chan struct{}, 1),
		pendingBackgroundSidecarLoop: make(map[uuid.UUID]string),
		meta:                         parts.meta,
		status:                       status,
		model:                        parts.model,
		timeline:                     parts.timeline,
		store:                        parts.sessionStore,
		hitlPolicy:                   parts.hitlPolicy,
		taskChecklist:                memory.NewTaskChecklist(),
		activeTimeline:               append([]contracts.ChatMessage(nil), parts.history...),
		eventBus:                     make(chan contracts.EventStream, 256),
		subscribers:                  make(map[*subscriber]struct{}),
		aeComms:                      parts.aeComms,
		agentMailbox:                 parts.mailbox,
		browser:                      parts.sessionOptions.browser,
	}
	if loop := parts.sessionOptions.experienceLoop; loop != nil {
		s.stager = loop.stager
		s.reportedObservation = loop.job.Report.Observed
	}

	var err error
	s.fileManager, err = actuators.NewFileManager(parts.meta.Cwd)
	if err != nil {
		cancel(err)
		return nil, fmt.Errorf("session workspace: %w", err)
	}
	s.meta.Cwd = s.fileManager.Root()
	if err := parts.sessionStore.SaveMeta(s.meta); err != nil {
		cancel(err)
		return nil, err
	}

	var systemPrompt string

	if s.meta.AgentKind == contracts.ExperienceLoopAgent {
		s.configureMemoryTools()
		systemPrompt, err = prompts.GetExperienceLoopSystemPrompt()
		if err != nil {
			cancel(err)
			return nil, err
		}
	} else {
		s.configureFileTools()
		s.skillRegistry, err = memory.LoadSkillRegistry(s.meta.Cwd)
		if err != nil {
			cancel(err)
			return nil, fmt.Errorf("load skill registry: %w", err)
		}
		s.configureMemoryTools()
		s.configureWebTools()
		s.configureBrowserTools()

		if s.meta.AgentKind == contracts.InteractiveAgent {
			s.configureDelegationTools()
		}
		if err := s.configureMCPTools(parts.sessionOptions.mcpServers); err != nil {
			cancel(err)
			return nil, err
		}

		systemPrompt, err = prompts.GetBasicSystemPrompt(s.availableTools, s.availableSkills, s.meta.Cwd, parts.sessionOptions.memoryContext)
		if err != nil {
			cancel(err)
			return nil, err
		}
	}

	maxTurns := uint64(math.MaxUint32)
	if s.meta.MaxTurns != nil {
		maxTurns = *s.meta.MaxTurns
	}
	seed := sessionSeed(s.meta.ID)
	opts := append(
		[]agent.AgentOptions(nil),
		agent.WithMaxTurns(maxTurns),
		agent.WithSeed(seed),
	)
	opts = append(opts, agent.WithAutoCompaction(s.shouldCompact, s.autoCompact))
	if len(s.availableTools) > 0 {
		opts = append(opts, agent.WithTools(s.availableTools...))
	}
	if parts.evalFunc != nil {
		opts = append(opts, agent.WithEval(parts.evalFunc))
	}

	s.agent, err = agent.NewAgent(
		s.model,
		s.meta.AgentKind,
		s.agentMailbox,
		s.commitMessages,
		s.eventBus,
		s.userCancellation,
		s.GenToolCallDispatchHandler(),
		systemPrompt,
		opts...,
	)
	if err != nil {
		cancel(err)
		return nil, err
	}

	state, err := getLatestTaskChecklist(s.timeline, s.timeline.CurrentHeadEventID())
	if err != nil {
		cancel(err)
		return nil, fmt.Errorf("reconstruct task checklist: %w", err)
	}
	if err := s.taskChecklist.Restore(state); err != nil {
		cancel(err)
		return nil, fmt.Errorf("restore task checklist: %w", err)
	}

	s.wg.Go(func() {
		s.handlerForSessionEvents(s.ctx)
	})
	if !concluded {
		s.wg.Go(func() {
			s.agent.StartLoop(s.ctx, s.activeTimeline)
		})
	}
	switch s.meta.AgentKind {
	case contracts.InteractiveAgent:
		s.wg.Go(func() {
			s.subscribeForAgentMessages()
		})
	}

	s.wg.Go(func() {
		<-s.ctx.Done()
		s.releaseSubscribers()
	})

	return s, nil
}

func (s *InfaiAgentSession) Meta() store.SessionMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	meta := s.meta
	meta.Offsprings = append([]uuid.UUID(nil), meta.Offsprings...)
	return meta
}

func (s *InfaiAgentSession) SetProjectBriefUpdate(update contracts.ProjectBriefUpdate) {
	s.agentMailbox.SetProjectBriefUpdate(update)
}

func (s *InfaiAgentSession) AddOffspring(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.meta.Offsprings = append(s.meta.Offsprings, id)
}

func (s *InfaiAgentSession) TrackBackgroundSidecar(id uuid.UUID, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingBackgroundSidecarLoop[id] = name
}

func (s *InfaiAgentSession) Status() contracts.SessionStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *InfaiAgentSession) ViewTimeline() ([]store.Event, uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events, err := s.timeline.LoadEntireTimeline()
	head := s.timeline.CurrentHeadEventID()
	if s.pendingBranchParent != uuid.Nil {
		head = s.pendingBranchParent
	}
	return events, head, err
}

// GetReport snapshots the session's meta and entire timeline, every branch with
// each event's full payload. It requires an idle session; the status, metadata
// and timeline are read under one lock so a turn cannot append mid-export.
func (s *InfaiAgentSession) GetReport() (report.SessionTimeline, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status != contracts.SessionIdle {
		return report.SessionTimeline{}, fmt.Errorf("%w: wait for the current turn to finish", harnessErr.ErrSessionNotIdle)
	}
	events, err := s.timeline.LoadEntireTimeline()
	if err != nil {
		return report.SessionTimeline{}, err
	}
	head := s.timeline.CurrentHeadEventID()
	if s.pendingBranchParent != uuid.Nil {
		head = s.pendingBranchParent
	}
	records, err := CompleteResolveRawTimelineEventsToRecords(s.timeline, events)
	if err != nil {
		return report.SessionTimeline{}, err
	}
	for i := range events {
		events[i].Record = &records[i]
	}
	meta := s.meta
	meta.Offsprings = append([]uuid.UUID(nil), meta.Offsprings...)
	return report.SessionTimeline{Meta: meta, Events: events, Head: head}, nil
}

func (s *InfaiAgentSession) SelectBranch(eventID uuid.UUID) (contracts.TaskChecklistState, error) {
	s.mu.Lock()
	if s.meta.AgentKind == contracts.SidecarLoopAgent || s.meta.AgentKind == contracts.ExperienceLoopAgent {
		s.mu.Unlock()
		return contracts.TaskChecklistState{}, errors.New(string(s.meta.AgentKind) + " sessions cannot select a branch")
	}
	if s.status != contracts.SessionIdle {
		s.mu.Unlock()
		return contracts.TaskChecklistState{}, fmt.Errorf("session must be idle before selecting a branch")
	}
	if !s.agentMailbox.IsEmpty() {
		s.mu.Unlock()
		return contracts.TaskChecklistState{}, errors.New("session has queued messages")
	}
	s.mu.Unlock()

	if _, err := s.timeline.LoadEvent(eventID); err != nil {
		return contracts.TaskChecklistState{}, err
	}

	checklist, err := getLatestTaskChecklist(s.timeline, eventID)
	if err != nil {
		return contracts.TaskChecklistState{}, err
	}

	// Validated before anything is changed, because a corrupted checklist must
	// not leave the session half-switched onto the branch.
	if err := memory.ValidateTaskChecklistState(checklist); err != nil {
		return contracts.TaskChecklistState{}, err
	}

	encoded, err := json.Marshal(checklist)
	if err != nil {
		return contracts.TaskChecklistState{}, fmt.Errorf("encode task checklist for clients: %w", err)
	}
	payload := string(encoded)

	events, err := s.timeline.LoadActiveContextAt(eventID)
	if err != nil {
		return contracts.TaskChecklistState{}, err
	}

	history, err := TimelineHistory(s.timeline, events)
	if err != nil {
		return contracts.TaskChecklistState{}, err
	}

	if err := s.agent.ReplaceHistory(s.ctx, history); err != nil {
		return contracts.TaskChecklistState{}, err
	}
	s.heldLearning.Clear()

	s.mu.Lock()
	if !s.agentMailbox.IsEmpty() {
		s.mu.Unlock()
		return contracts.TaskChecklistState{}, errors.New("session received a queued message while switching branches")
	}
	if err := s.taskChecklist.Restore(checklist); err != nil {
		s.mu.Unlock()
		return contracts.TaskChecklistState{}, err
	}
	s.pendingBranchParent = eventID
	s.activeTimeline = append([]contracts.ChatMessage(nil), history...)
	s.mu.Unlock()

	// The checklist now belongs to the branch, and a joined client renders it
	// from this event, so tell them rather than let the header go stale.
	s.publish(contracts.EventStream{Kind: contracts.EventToolTaskCheckList, Timestamp: time.Now().UTC(), Content: &payload})
	return checklist, nil
}

func (s *InfaiAgentSession) Rename(name string) error {
	s.mu.Lock()

	switch s.status {
	case contracts.SessionCompleted, contracts.SessionMaxIterationExhausted, contracts.SessionTombstone:
		fatalErr := s.fatalErr
		s.mu.Unlock()
		if fatalErr != nil {
			return fmt.Errorf("session is concluded: %w", fatalErr)
		}
		return errors.New("session is concluded")
	}

	s.meta.Name = name
	s.meta.UpdatedAt = time.Now().UTC()
	meta := s.meta
	s.mu.Unlock()
	return s.store.SaveMeta(meta)
}

// EnqueueUserMessage sends a human message; recall, when set, is what the
// harness recalled for it and never comes from the client.
func (s *InfaiAgentSession) EnqueueUserMessage(ctx context.Context, input contracts.UserInput, recall *contracts.MemoryRecall) error {
	if input.Empty() {
		return fmt.Errorf("%w: message is required", harnessErr.ErrInvalidInput)
	}
	images, err := vision.ValidateInputs(input.Images)
	if err != nil {
		return fmt.Errorf("%w: %v", harnessErr.ErrInvalidInput, err)
	}
	input.Images = images

	s.mu.Lock()
	switch s.meta.AgentKind {
	case contracts.SidecarLoopAgent:
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", harnessErr.ErrInvalidInput, "sidecar_loop agent does not support enqueue user messages")
	case contracts.SingleLoopAgent:
		s.mu.Unlock()
		return fmt.Errorf("%w: %s", harnessErr.ErrInvalidInput, "single_loop agent does not support enqueue user messages")
	}

	switch s.status {
	case contracts.SessionCompacting:
		s.mu.Unlock()
		return errors.New("session is compacting")
	case contracts.SessionCompleted, contracts.SessionMaxIterationExhausted, contracts.SessionTombstone:
		fatalErr := s.fatalErr
		s.mu.Unlock()
		if fatalErr != nil {
			return fmt.Errorf("session is concluded: %w", fatalErr)
		}
		return errors.New("session is concluded")
	default:
		select {
		case <-s.ctx.Done():
			s.mu.Unlock()
			return context.Cause(s.ctx)
		default:
		}

		if err := contracts.ValidateUserInput(s.model.GetModelSpecs().Model(), input); err != nil {
			s.mu.Unlock()
			return fmt.Errorf("%w: %v", harnessErr.ErrInvalidInput, err)
		}

		select {
		case <-ctx.Done():
			s.mu.Unlock()
			return ctx.Err()
		default:
		}
	}

	if s.meta.Name == "" {
		s.meta.Name = sessionNameFromPrompt(input.Text)
		s.meta.UpdatedAt = time.Now().UTC()
	}
	meta := s.meta
	s.mu.Unlock()

	if err := s.store.SaveMeta(meta); err != nil {
		s.l.Error("persist session metadata", "session_id", meta.ID, "error", err)
	}

	// Translate resource references before the message becomes a user message,
	// so a resource that cannot be read never blocks the send.
	if s.mcpManager != nil {
		input.Text = s.expandResourceReferences(ctx, input.Text)
	}

	message := contracts.NewUserMessageWithInput(input)
	message.MemoryRecall = recall
	if err := s.agentMailbox.SendMessage(ctx, message); err != nil {
		return err
	}
	return nil
}

func (s *InfaiAgentSession) CancelTurn() error {
	s.mu.Lock()
	if s.ctx.Err() != nil || (s.status != contracts.SessionBusy && s.status != contracts.SessionWaitingApproval) {
		s.mu.Unlock()
		return harnessErr.ErrNoTurnToCancel
	}

	select {
	case s.userCancellation <- struct{}{}:
	default:
	}

	pending := s.pendingApproval
	s.pendingApproval = nil
	pendingMCPElicit := s.pendingElicitation
	s.pendingElicitation = nil
	s.mu.Unlock()

	if pending != nil {
		decision := contracts.ApprovalConclusion{
			ReqID:       pending.request.ID,
			Fingerprint: pending.request.Fingerprint,
			Decision:    contracts.ApprovalDeny,
			Reason:      userCanceledApprovalReason,
		}
		s.publish(contracts.EventStream{
			Kind:       contracts.EventApprovalResolved,
			Timestamp:  time.Now().UTC(),
			HITLCall:   &pending.request,
			HITLResult: &decision,
		})
		pending.decision <- decision
	}

	if pendingMCPElicit != nil {
		pendingMCPElicit.conclusion <- contracts.ElicitationConclusion{ReqID: pendingMCPElicit.request.ID, Action: contracts.ElicitationCancel}
	}
	return nil
}

func (s *InfaiAgentSession) ResolveApproval(id uuid.UUID, decision contracts.ApprovalConclusion) error {
	if decision.Decision == contracts.ApprovalHold {
		return s.holdLearningCountdown(id, decision.Fingerprint)
	}

	var (
		request contracts.ApprovalRequest
		pending *pendingApproval
	)

	if err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()

		switch s.status {
		case contracts.SessionCompleted, contracts.SessionMaxIterationExhausted, contracts.SessionTombstone:
			fatalErr := s.fatalErr
			if fatalErr != nil {
				return fmt.Errorf("session is concluded: %w", fatalErr)
			}
			return errors.New("session is concluded")

		default:
			switch {
			case s.pendingApproval == nil, s.pendingApproval.request.ID != id:
				return errors.New("approval not found or already resolved")

			case subtle.ConstantTimeCompare([]byte(s.pendingApproval.request.Fingerprint), []byte(decision.Fingerprint)) != 1:
				return errors.New("invalid approval fingerprint")

			case decision.Decision != contracts.ApprovalApprove &&
				decision.Decision != contracts.ApprovalDeny &&
				decision.Decision != contracts.ApprovalDenyWithReason:
				return errors.New("invalid approval decision")

			case s.pendingApproval.request.ToolCall.Function.Name == contracts.LearnFromExperienceTool &&
				decision.Decision != contracts.ApprovalApprove:

				if decision.Decision != contracts.ApprovalDenyWithReason || decision.Guidance == nil {
					return fmt.Errorf("%s takes an approval or guidance", contracts.LearnFromExperienceTool)
				}
				reason, err := decision.Guidance.Reason()
				if err != nil {
					return err
				}

				decision.Reason = reason
			}
		}

		pending = s.pendingApproval
		s.pendingApproval = nil
		request = pending.request

		return nil
	}(); err != nil {
		return err
	}

	// The decision is validated and released here; moving the session's status
	// is the hub's decision, taken from the event.
	s.publish(contracts.EventStream{Kind: contracts.EventApprovalResolved, Timestamp: time.Now().UTC(), HITLCall: &request, HITLResult: &decision})
	pending.decision <- decision

	return nil
}

func (s *InfaiAgentSession) lastAnswer() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, message := range slices.Backward(s.activeTimeline) {
		if message.Role == "assistant" && strings.TrimSpace(message.Text()) != "" {
			return message.Text()
		}
	}
	return ""
}

// lastEvalResult is the gate outcome carried by the most recent graded answer
// in the committed timeline. Reading it there keeps the message the single
// source of truth, including across a resume.
func (s *InfaiAgentSession) lastEvalResult() *contracts.EvalResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, message := range slices.Backward(s.activeTimeline) {
		if message.Eval != nil {
			return message.Eval
		}
	}
	return nil
}

func (s *InfaiAgentSession) taskChecklistSnapshot() *contracts.TaskChecklistState {
	checklist, err := getLatestTaskChecklist(s.timeline, s.timeline.CurrentHeadEventID())
	if err != nil {
		s.l.Warn("read sidecar task checklist", "session_id", s.meta.ID, "error", err)
		return nil
	}
	if len(checklist.Items) == 0 {
		return nil
	}
	return &checklist
}

// moveStatusLocked is how an event moves the session's status. It is the only
// writer while the session is live, so the rule lives in contracts.IsInConcludedState
// rather than in each reader: a status a session has concluded on is final, and
// an event still unwinding during teardown must not revive the session it just
// concluded. That is what keeps a delegated session's row off a status it has
// already left.
//
// NOTE: The caller must hold s.mu.
func (s *InfaiAgentSession) moveStatusLocked(status contracts.SessionStatus) {
	if contracts.IsInConcludedState(s.meta.AgentKind, s.status) {
		return
	}
	s.status = status
}

// reportStatusToParent tells the session that delegated this one what it is
// doing. A session the engine created for itself has no parent to tell. The
// report carries the session's own identity and status, so the caller can show
// the child without joining it: the parent fans each report out to its clients.
func (s *InfaiAgentSession) reportStatusToParent(status contracts.SessionStatus) {
	s.mu.Lock()
	parentID, id, name, kind := s.meta.ParentID, s.meta.ID, s.meta.Name, s.meta.AgentKind
	s.mu.Unlock()

	if parentID == uuid.Nil || (kind != contracts.SidecarLoopAgent && kind != contracts.ExperienceLoopAgent) {
		return
	}

	payload, err := json.Marshal(contracts.ChildStatus{ID: id, Name: name, AgentKind: kind, Status: status})
	if err != nil {
		s.l.Error("encode child status", "session_id", id, "error", err)
		return
	}
	if err := s.aeComms.Send(s.ctx, &comms.AgentComm{
		From:    id,
		To:      parentID,
		Kind:    comms.AgentCommKindChildStatus,
		Payload: payload,
	}); err != nil {
		s.l.Warn("report child status", "session_id", id, "parent", parentID, "error", err)
	}
}

func (s *InfaiAgentSession) sendResultToParent(ctx context.Context, response comms.DelegatedTaskResponse) {
	s.mu.Lock()
	response.Name, response.AgentKind = s.meta.Name, s.meta.AgentKind
	s.mu.Unlock()

	payload, err := json.Marshal(response)
	if err != nil {
		s.l.ErrorContext(ctx, "encode child result", "session_id", s.meta.ID, "error", err)
		return
	}
	if err := s.aeComms.Send(ctx, &comms.AgentComm{From: s.meta.ID, To: s.meta.ParentID, Kind: comms.AgentCommKindChildResult, Payload: payload}); err != nil {
		s.l.ErrorContext(ctx, "send child result", "session_id", s.meta.ID, "error", err)
	}
}

func (s *InfaiAgentSession) handlerForSessionEvents(ctx context.Context) {
	for {
		var event contracts.EventStream

		select {
		case <-ctx.Done():
			return
		case event = <-s.eventBus:
		}

		switch event.Kind {
		case contracts.DeltaContent,
			contracts.DeltaReasoning,
			contracts.EventProviderEvent,
			contracts.EventToolCall,
			contracts.EventToolResult,
			contracts.EventToolTaskCheckList,
			contracts.EventSkillLoad,
			contracts.EventMessageFromAgentInbox,
			contracts.EventArtifact,
			contracts.EventEvalResult,
			contracts.EventChildStatus:
			s.mu.Lock()
			s.inFlight = append(s.inFlight, event)
			s.notifySubscribers(event)
			s.mu.Unlock()

		case contracts.NotifyAgentUsage:
			var usage contracts.TokenUsage
			if err := json.Unmarshal([]byte(*event.Content), &usage); err != nil {
				s.l.Warn("discard undecodable agent usage", "session_id", s.meta.ID, "error", err)
			} else {
				s.recordLastTurnUsage(usage)
			}

			s.mu.Lock()
			s.inFlight = append(s.inFlight, event)
			s.notifySubscribers(event)
			s.mu.Unlock()

		case contracts.EventSessionTransitionState:
			// The agent reports the eventStatus of its own loop. A runnable report
			// must not end an operation the session is running: the agent
			// publishes idle just before it parks, so that report can arrive
			// after the session has already moved on.
			eventStatus := contracts.SessionStatus(*event.Content)

			s.mu.Lock()
			if eventStatus == contracts.SessionIdle || eventStatus == contracts.SessionBusy {
				if s.status == contracts.SessionIdle || s.status == contracts.SessionBusy {
					s.moveStatusLocked(eventStatus)
				}
			} else {
				s.moveStatusLocked(eventStatus)
			}
			current := s.status
			s.inFlight = append(s.inFlight, event)
			s.notifySubscribers(event)
			s.mu.Unlock()

			s.reportStatusToParent(current)

			// The loop is not coming back from here, so this is how the session
			// ended.
			if eventStatus == contracts.SessionCompleted || eventStatus == contracts.SessionMaxIterationExhausted {
				lastEval := s.lastEvalResult()

				reason := ""
				if eventStatus == contracts.SessionMaxIterationExhausted && lastEval != nil && !lastEval.Passed {
					reason = lastEval.Output
				}
				s.recordSessionConclusion(eventStatus, reason)

				switch s.meta.AgentKind {
				case contracts.ExperienceLoopAgent:
					outcome := ""
					if s.stager != nil {
						outcome = s.stager.Outcome()
					}
					if outcome == "" {
						outcome = "the learning job ended without a conclusion"
					}
					s.sendResultToParent(ctx, comms.DelegatedTaskResponse{
						From: s.meta.ID, Status: eventStatus, Summary: outcome,
					})

				case contracts.SidecarLoopAgent:
					response := comms.DelegatedTaskResponse{
						From:          s.meta.ID,
						Status:        eventStatus,
						Eval:          lastEval,
						Summary:       s.lastAnswer(),
						TaskChecklist: s.taskChecklistSnapshot(),
					}
					switch {
					case lastEval != nil && !lastEval.Passed:
						response.Error = fmt.Sprintf("acceptance script failed after %d attempt(s): %s", lastEval.Attempt, lastEval.Output)
					case eventStatus == contracts.SessionMaxIterationExhausted:
						response.Error = "sidecar exhausted its turn budget"
					case response.Summary == "":
						response.Error = "sidecar completed without an answer"
					}
					s.sendResultToParent(ctx, response)
				}
			}

		case contracts.EventManualCompactionTriggered,
			contracts.EventAutoCompactionTriggered:
			// A status that moves without a status report is announced as one,
			// otherwise a client following only the stream keeps believing the
			// session is runnable while it is busy compacting.
			compacting := string(contracts.SessionCompacting)
			compactingEvent := contracts.EventStream{Kind: contracts.EventSessionTransitionState, Timestamp: time.Now().UTC(), Content: &compacting}

			s.mu.Lock()
			s.moveStatusLocked(contracts.SessionCompacting)
			status := s.status
			s.inFlight = append(s.inFlight, event, compactingEvent)
			s.notifySubscribers(event)
			s.notifySubscribers(compactingEvent)
			s.mu.Unlock()

			s.reportStatusToParent(status)

		case contracts.EventCompactionExecuted:
			// A compaction is over, so the session is runnable again whether it
			// produced a summary or failed; this is the only event that clears
			// SessionCompacting. An automatic compaction is followed by the
			// agent's next busy report, which is what resumes that turn.
			idle := string(contracts.SessionIdle)
			idleEvent := contracts.EventStream{Kind: contracts.EventSessionTransitionState, Timestamp: time.Now().UTC(), Content: &idle}

			s.mu.Lock()
			s.moveStatusLocked(contracts.SessionIdle)
			status := s.status
			s.inFlight = append(s.inFlight, event, idleEvent)
			s.notifySubscribers(event)
			s.notifySubscribers(idleEvent)
			s.mu.Unlock()

			s.reportStatusToParent(status)

		case contracts.EventApprovalRequested:
			// The approval request itself is in the joined view; the status says
			// the session is not runnable until it is resolved.
			waiting := string(contracts.SessionWaitingApproval)
			waitingEvent := contracts.EventStream{Kind: contracts.EventSessionTransitionState, Timestamp: time.Now().UTC(), Content: &waiting}

			s.mu.Lock()
			s.moveStatusLocked(contracts.SessionWaitingApproval)
			status := s.status
			s.inFlight = append(s.inFlight, event, waitingEvent)
			s.notifySubscribers(event)
			s.notifySubscribers(waitingEvent)
			s.mu.Unlock()

			s.reportStatusToParent(status)

		case contracts.EventApprovalResolved:
			// Resolving an approval only releases the waiting tool call. The
			// agent is the one that reports the session busy again, so that is
			// the status the resolution moves to.
			busy := string(contracts.SessionBusy)
			busyEvent := contracts.EventStream{Kind: contracts.EventSessionTransitionState, Timestamp: time.Now().UTC(), Content: &busy}

			s.mu.Lock()
			s.moveStatusLocked(contracts.SessionBusy)
			status := s.status
			s.inFlight = append(s.inFlight, event, busyEvent)
			s.notifySubscribers(event)
			s.notifySubscribers(busyEvent)
			s.mu.Unlock()

			s.reportStatusToParent(status)

		case contracts.EventElicitationRequested:
			waiting := string(contracts.SessionWaitingApproval)
			waitingEvent := contracts.EventStream{Kind: contracts.EventSessionTransitionState, Timestamp: time.Now().UTC(), Content: &waiting}

			s.mu.Lock()
			s.moveStatusLocked(contracts.SessionWaitingApproval)
			status := s.status
			s.inFlight = append(s.inFlight, event, waitingEvent)
			s.notifySubscribers(event)
			s.notifySubscribers(waitingEvent)
			s.mu.Unlock()

			s.reportStatusToParent(status)

		case contracts.EventElicitationResolved:
			busy := string(contracts.SessionBusy)
			busyEvent := contracts.EventStream{Kind: contracts.EventSessionTransitionState, Timestamp: time.Now().UTC(), Content: &busy}

			s.mu.Lock()
			s.moveStatusLocked(contracts.SessionBusy)
			status := s.status
			s.inFlight = append(s.inFlight, event, busyEvent)
			s.notifySubscribers(event)
			s.notifySubscribers(busyEvent)
			s.mu.Unlock()

			s.reportStatusToParent(status)

		case contracts.EventSessionFatal:
			reason := "session concluded"
			if event.Content != nil {
				reason = *event.Content
			}
			cause := errors.New(reason)

			// The reason reaches the clients before the context dies, because
			// the cancellation is what ends this loop.
			s.mu.Lock()
			s.fatalErr = cause
			s.moveStatusLocked(contracts.SessionTombstone)
			status := s.status
			s.inFlight = append(s.inFlight, event)
			s.notifySubscribers(event)
			s.mu.Unlock()

			switch s.meta.AgentKind {
			case contracts.SidecarLoopAgent:
				s.sendResultToParent(ctx, comms.DelegatedTaskResponse{
					From:          s.meta.ID,
					Status:        contracts.SessionTombstone,
					Error:         reason,
					Summary:       s.lastAnswer(),
					Eval:          s.lastEvalResult(),
					TaskChecklist: s.taskChecklistSnapshot(),
				})

			case contracts.ExperienceLoopAgent:
				response := comms.DelegatedTaskResponse{
					From:   s.meta.ID,
					Status: contracts.SessionTombstone,
					Error:  reason,
				}
				if s.stager != nil {
					response.Summary = s.stager.Outcome()
				}
				s.sendResultToParent(ctx, response)
			}

			// Before the cancel: a report sent after it has no live session to
			// carry it.
			s.reportStatusToParent(status)
			s.cancel(cause)
			// The context ending does not close MCP on its own, and
			// CloseWithReason cannot be used here: it waits on this goroutine.
			s.closeMCPManager()

			s.recordSessionConclusion(status, reason)

		default:
			s.l.Warn("session received an event no case handles so dropping it", "session_id", s.meta.ID, "kind", event.Kind)
		}
	}
}

// commitMessages durably appends one batch of agent messages and only then
// exposes them in the session's committed history. The agent loop calls it
// through its commit callback and blocks until it returns. A durable write
// failure is fatal to the session, so the write path owns that transition.
func (s *InfaiAgentSession) commitMessages(ctx context.Context, messages []contracts.ChatMessage) error {
	if len(messages) == 0 {
		return nil
	}

	s.mu.Lock()
	branchParent := s.pendingBranchParent
	s.mu.Unlock()

	for i := range messages {
		message := messages[i]
		record := store.Record{Kind: store.KindMessage, Timestamp: time.Now().UTC(), Message: &message}

		var err error
		// The first message after a branch selection re-parents itself onto the
		// selected event; every later message walks forward from it.
		if i == 0 && branchParent != uuid.Nil {
			_, err = s.timeline.BranchFromEventID(record, branchParent)
		} else {
			_, err = s.timeline.AppendToHead(record)
		}
		if err != nil {
			commitErr := fmt.Errorf("persist message: %w", err)
			s.l.ErrorContext(ctx, "session could not persist its timeline", "session_id", s.meta.ID, "error", err)

			reason := commitErr.Error()
			s.publish(contracts.EventStream{Kind: contracts.EventSessionFatal, Timestamp: time.Now().UTC(), Content: &reason})

			return commitErr
		}
	}

	s.mu.Lock()
	s.activeTimeline = append(s.activeTimeline, messages...)
	if branchParent != uuid.Nil && s.pendingBranchParent == branchParent {
		s.pendingBranchParent = uuid.Nil
	}
	// Everything a client has been sent up to here is durable now and part of
	// activeTimeline, so the in-flight log starts empty and a client that joins
	// later reads the same content out of history instead.
	s.inFlight = s.inFlight[:0]
	s.meta.UpdatedAt = time.Now().UTC()
	meta := s.meta
	s.mu.Unlock()

	if err := s.store.SaveMeta(meta); err != nil {
		s.l.Error("persist session metadata", "session_id", meta.ID, "error", err)
	}
	return nil
}

// commitCompaction durably records a checkpoint and replaces the committed
// history with the continuation the agent should continue from.
func (s *InfaiAgentSession) commitCompaction(commit compactionCommit) error {
	if _, err := s.timeline.AppendToHead(store.Record{
		Kind:      store.KindCompaction,
		Timestamp: time.Now().UTC(),
		Compaction: &store.CompactionRecord{
			Summary:       commit.Summary,
			TaskChecklist: &commit.TaskChecklist,
		},
	}); err != nil {
		return fmt.Errorf("persist compaction: %w", err)
	}

	s.mu.Lock()
	s.activeTimeline = append([]contracts.ChatMessage(nil), commit.History...)
	s.inFlight = s.inFlight[:0]
	s.mu.Unlock()
	s.heldLearning.Clear()
	return nil
}

func (s *InfaiAgentSession) subscribeForAgentMessages() {
	unsubscribe, err := s.aeComms.Subscribe(comms.AgentCommKindResultSidecarBackground, func(ac *comms.AgentComm) {
		var response comms.DelegatedTaskResponse
		if err := json.Unmarshal(ac.Payload, &response); err != nil {
			s.l.WarnContext(s.ctx, "dropping undecodable sidecar answer", "session_id", s.meta.ID, "error", err)
			return
		}
		if response.From != ac.From {
			s.l.WarnContext(s.ctx, "missmatch if response from and acfrom", "response.from", response.From, "ac.From", ac.From)
			return
		}
		s.mu.Lock()
		_, pending := s.pendingBackgroundSidecarLoop[response.From]
		if !pending {
			s.mu.Unlock()
			return
		}
		if err := s.agentMailbox.SendMessage(s.ctx, contracts.NewSidecarAgentResponse(
			delegate.SidecarLoopRespAsNonToolCallResult(response),
			delegate.ChildAttribution(response.Name, response.From),
		)); err != nil {
			s.mu.Unlock()
			s.l.ErrorContext(s.ctx, "could not deliver a sidecar answer", "session_id", s.meta.ID, "agent_id", response.From, "error", err)
			return
		}
		delete(s.pendingBackgroundSidecarLoop, response.From)
		s.mu.Unlock()
	})
	if err != nil {
		s.l.ErrorContext(s.ctx, "a session that cannot hear its sidecars cannot delegate",
			"session_id", s.meta.ID, "error", err)
		return
	}

	unsubscribeStatus, err := s.aeComms.Subscribe(comms.AgentCommKindChildStatus, func(ac *comms.AgentComm) {
		var status contracts.ChildStatus
		if err := json.Unmarshal(ac.Payload, &status); err != nil {
			s.l.WarnContext(s.ctx, "dropping undecodable child status", "session_id", s.meta.ID, "error", err)
			return
		}
		event := contracts.EventStream{Kind: contracts.EventChildStatus, Timestamp: time.Now().UTC(), Child: &status}
		s.publish(event)
	})
	if err != nil {
		s.l.ErrorContext(s.ctx, "a session that cannot hear its sidecars cannot show them",
			"session_id", s.meta.ID, "error", err)
		<-s.ctx.Done()
		unsubscribe()
		return
	}

	<-s.ctx.Done()
	unsubscribeStatus()
	unsubscribe()
}

func (s *InfaiAgentSession) settleBackgroundSidecars() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id, name := range s.pendingBackgroundSidecarLoop {
		message := contracts.NewSidecarAgentResponse(
			delegate.SidecarLoopRespAsNonToolCallResult(comms.DelegatedTaskResponse{From: id, Name: name, AgentKind: contracts.SidecarLoopAgent, Status: contracts.SessionTombstone, Error: "session closed"}),
			delegate.ChildAttribution(name, id),
		)
		if _, err := s.timeline.AppendToHead(store.Record{Kind: store.KindMessage, Timestamp: time.Now().UTC(), Message: &message}); err != nil {
			s.l.Error("persist closed sidecar answer", "session_id", s.meta.ID, "sidecar_id", id, "error", err)
			continue
		}
		s.activeTimeline = append(s.activeTimeline, message)
		delete(s.pendingBackgroundSidecarLoop, id)
	}
}

// releaseSubscribers ends every attached client's stream, so a client's
// read loop returns instead of waiting on a session that is gone.
func (s *InfaiAgentSession) releaseSubscribers() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for sub := range s.subscribers {
		delete(s.subscribers, sub)
		close(sub.events)
	}
}

func (s *InfaiAgentSession) Close() {
	s.CloseWithReason("session closed")
}

func (s *InfaiAgentSession) CloseWithReason(reason string) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		// Teardown leaves the concluded status readable, so a client that asks
		// after the session is gone still learns it is gone. The hub is already
		// stopping, so this is the one status the hub does not write.
		concluded := s.status == contracts.SessionCompleted ||
			s.status == contracts.SessionMaxIterationExhausted ||
			s.status == contracts.SessionTombstone
		s.status = contracts.SessionTombstone
		s.mu.Unlock()
		// A delegated session that was still running goes out with a tombstone:
		// its caller's row would otherwise sit on whatever it was doing last.
		// Cancelling ends the session the report is sent on, so it goes first.
		if !concluded {
			s.reportStatusToParent(contracts.SessionTombstone)
		}
		// A session that already concluded keeps the conclusion it recorded;
		// one that is only being closed records that, which is what happened.
		s.recordSessionConclusion(contracts.SessionTombstone, reason)
		s.cancel(harnessErr.ErrSessionClosed)
		s.closeMCPManager()
		s.wg.Wait()
		s.settleBackgroundSidecars()

		s.releaseSubscribers()
		if s.timeline != nil {
			_ = s.timeline.Close()
		}
		close(s.closeDone)
	})
	<-s.closeDone
}

func TimelineHistory(timeline *store.Timeline, events []store.Event) ([]contracts.ChatMessage, error) {
	records, err := CompleteResolveRawTimelineEventsToRecords(timeline, events)
	if err != nil {
		return nil, err
	}
	var history []contracts.ChatMessage
	for _, record := range records {
		switch record.Kind {
		case store.KindMessage:
			if record.Message != nil {
				history = append(history, *record.Message)
			}
		case store.KindCompaction:
			if record.Compaction == nil {
				continue
			}
			checklist := contracts.TaskChecklistState{Items: []contracts.TaskChecklistItem{}}
			if record.Compaction.TaskChecklist != nil {
				checklist = *record.Compaction.TaskChecklist
			}
			if err := memory.ValidateTaskChecklistState(checklist); err != nil {
				return nil, fmt.Errorf("invalid compacted task checklist: %w", err)
			}
			checklistContext, err := taskChecklistContextForCompaction(checklist)
			if err != nil {
				return nil, err
			}
			content, err := continuationContext(record.Compaction.Summary, checklistContext)
			if err != nil {
				return nil, err
			}
			history = append(history, contracts.NewUserMessage(content))
		}
	}
	return history, nil
}

func CompleteResolveRawTimelineEventsToRecords(timeline *store.Timeline, events []store.Event) ([]store.Record, error) {
	records := make([]store.Record, 0, len(events))
	for _, event := range events {
		record := event.Record
		if record == nil {
			resolved, err := timeline.ResolveRecord(event)
			if err != nil {
				return nil, err
			}
			record = &resolved
		}
		records = append(records, *record)
	}
	return records, nil
}

func sessionNameFromPrompt(prompt string) string {
	const maxRunes = 56
	title := strings.Join(strings.Fields(prompt), " ")
	if title == "" {
		return "Untitled session"
	}
	runes := []rune(title)
	if len(runes) <= maxRunes {
		return title
	}
	cut := maxRunes
	for i := maxRunes; i > maxRunes/2; i-- {
		if runes[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}
