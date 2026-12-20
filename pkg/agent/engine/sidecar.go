package engine

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/session"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

func (e *InfaiAgentEngine) AEHandleSpawnSidecar(msg *comms.AgentComm) {
	var request comms.DelegationToSidecarLoop
	err := json.Unmarshal(msg.Payload, &request)
	if err != nil {
		e.bgLogger.ErrorContext(e.ctx, "failed to unmarshal for spawnSidecar event in engine", "error", err)
		return
	}

	if request.ParentID != msg.From {
		err = errors.New("delegation parent does not match sender")
	}

	var childID uuid.UUID
	if err == nil {
		childID, err = e.createSidecarSession(msg.From, request, msg.Kind)
	}

	decision := comms.DelegationConformation{DelegatedTo: childID}
	if err != nil {
		decision.Err = err.Error()
	}

	payload, marshalErr := json.Marshal(decision)
	if marshalErr != nil {
		e.bgLogger.Error("encode delegation decision", "error", marshalErr)
		return
	}

	if sendErr := e.aseComms.SendToSessionAgent(
		e.ctx,
		msg.From,
		&comms.AgentComm{
			Kind:    comms.AgentCommDelegationConformation,
			To:      msg.From,
			Payload: payload,
		},
	); sendErr != nil {
		e.bgLogger.Warn("deliver delegation decision", "parent", msg.From, "error", sendErr)
	}
}

func (e *InfaiAgentEngine) createSidecarSession(parentID uuid.UUID, request comms.DelegationToSidecarLoop, kind comms.AgentCommKind) (uuid.UUID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	select {
	case <-e.stopCh:
		return uuid.Nil, harnessErr.ErrEngineShuttingDown
	default:
	}

	parent, ok := e.activeSessionAgents[parentID]
	if !ok {
		return uuid.Nil, errors.New("delegation parent is not active")
	}
	parentMeta := parent.Meta()
	if parentMeta.AgentKind != contracts.InteractiveAgent || parent.Status() == contracts.SessionTombstone {
		return uuid.Nil, errors.New("delegation parent is not active")
	}

	engineLLMProviders, ok := e.LLMProvider(parentMeta.Provider)
	if !ok {
		return uuid.Nil, harnessErr.ErrNoProvider
	}

	model, ok := engineLLMProviders.Models[parentMeta.Model]
	if !ok {
		return uuid.Nil, fmt.Errorf("engine: model %q not configured for provider %q", parentMeta.Model, parentMeta.Provider)
	}

	// The sidecar inherits the policy its parent is running under at spawn time.
	activePolicy, err := e.resolvePolicyName(parent.ActivePolicyName())
	if err != nil {
		return uuid.Nil, err
	}
	toolConfig, err := store.LoadToolConfig()
	if err != nil {
		return uuid.Nil, fmt.Errorf("load MCP config: %w", err)
	}

	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}

	if err := e.aseComms.RegisterSessionAgent(id); err != nil {
		return uuid.Nil, err
	}
	cwd := request.Cwd
	if cwd == "" {
		cwd = parentMeta.Cwd
	}
	child, err := session.NewSession(
		e.ctx,
		id,
		request.AgentName,
		contracts.SidecarLoopAgent,
		parentMeta.ProjectID,
		cwd,
		contracts.NewProvisionedModel(
			engineLLMProviders.Id,
			parentMeta.Provider,
			engineLLMProviders.BaseEndpoint,
			engineLLMProviders.APIType,
			engineLLMProviders.Auth,
			model,
		),
		e.sessionStore,
		e.aseComms.NewSessionAgentComms(id),
		e.bgLogger.WithGroup("session"),
		session.WithParent(parentID),
		session.WithHITLPolicy(activePolicy),
		session.WithSidecarLoop(request.Task, request.AcceptanceScript, request.MaxTurns),
		session.WithMCPServers(toolConfig.MCPServers),
		session.WithBrowser(e.sessionBrowser(id)),
		session.WithMemoryContext(e.memoryContext(parentMeta.ProjectID)),
	)
	if err != nil {
		e.aseComms.UnregisterSessionAgent(id)
		return uuid.Nil, err
	}

	parentMeta.Offsprings = append(parentMeta.Offsprings, id)
	if err := e.sessionStore.SaveMeta(parentMeta); err != nil {
		child.Close()
		e.aseComms.UnregisterSessionAgent(id)
		return uuid.Nil, err
	}
	parent.AddOffspring(id)
	e.activeSessionAgents[id] = child
	if e.children[parentID] == nil {
		e.children[parentID] = make(map[uuid.UUID]comms.AgentCommKind)
	}
	e.children[parentID][id] = kind
	return id, nil
}
