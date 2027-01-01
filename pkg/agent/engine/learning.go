package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/session"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

const experienceLoopTurns = 30

func (e *InfaiAgentEngine) AEHandleSpawnLearning(msg *comms.AgentComm) {
	var request comms.LearnFromExperience
	err := json.Unmarshal(msg.Payload, &request)
	if err == nil && request.ParentID != msg.From {
		err = errors.New("learning parent does not match sender")
	}
	var childID uuid.UUID
	if err == nil {
		var job contracts.LearningJob
		job, err = e.buildLearningJob(msg.From, request.LearnFromExperienceArgs)
		if err == nil {
			childID, err = e.createLearningSession(msg.From, job)
		}
	}

	decision := comms.DelegationConformation{DelegatedTo: childID}
	if err != nil {
		decision.Err = err.Error()
	}
	payload, marshalErr := json.Marshal(decision)
	if marshalErr != nil {
		e.bgLogger.Error("encode learning decision", "session_id", msg.From, "error", marshalErr)
		return
	}
	if sendErr := e.aseComms.SendToSessionAgent(e.ctx, msg.From, &comms.AgentComm{
		Kind:    comms.AgentCommDelegationConformation,
		To:      msg.From,
		Payload: payload,
	}); sendErr != nil {
		e.bgLogger.Warn("deliver learning decision", "session_id", msg.From, "error", sendErr)
	}
}

func (e *InfaiAgentEngine) buildLearningJob(parentID uuid.UUID, report contracts.LearnFromExperienceArgs) (contracts.LearningJob, error) {
	parent, ok := e.Session(parentID)
	if !ok {
		return contracts.LearningJob{}, errors.New("learning parent is not active")
	}
	return memory.NewLearningJob(e.memoryStore, e.memoryIndex.Load(), parent.Meta().ProjectID, report)
}

func (e *InfaiAgentEngine) createLearningSession(parentID uuid.UUID, job contracts.LearningJob) (uuid.UUID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	select {
	case <-e.stopCh:
		return uuid.Nil, harnessErr.ErrEngineShuttingDown
	default:
	}

	parent, ok := e.activeSessionAgents[parentID]
	if !ok {
		return uuid.Nil, errors.New("learning parent is not active")
	}

	parentMeta := parent.Meta()
	if parentMeta.AgentKind != contracts.InteractiveAgent || parent.Status() == contracts.SessionTombstone {
		return uuid.Nil, errors.New("learning parent is not active")
	}

	provider, ok := e.LLMProvider(parentMeta.Provider)
	if !ok {
		return uuid.Nil, harnessErr.ErrNoProvider
	}
	model, ok := provider.Models[parentMeta.Model]
	if !ok {
		return uuid.Nil, fmt.Errorf("engine: model %q not configured for provider %q", parentMeta.Model, parentMeta.Provider)
	}

	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	if err := e.aseComms.RegisterSessionAgent(id); err != nil {
		return uuid.Nil, err
	}

	name := fmt.Sprintf("learning #%d", e.countLearningOffspring(parentID, parentMeta.Offsprings)+1)
	loop, err := session.NewSession(
		e.ctx,
		id,
		name,
		contracts.ExperienceLoopAgent,
		parentMeta.ProjectID,
		parentMeta.Cwd,
		contracts.NewProvisionedModel(
			provider.Id,
			parentMeta.Provider,
			provider.BaseEndpoint,
			provider.APIType,
			provider.Auth,
			model,
		),
		e.sessionStore,
		e.aseComms.NewSessionAgentComms(id),
		e.bgLogger.WithGroup("session"),
		session.WithParent(parentID),
		session.WithExperienceLoop(job, experienceLoopTurns),
	)
	if err != nil {
		e.aseComms.UnregisterSessionAgent(id)
		return uuid.Nil, err
	}

	parentMeta.Offsprings = append(parentMeta.Offsprings, id)
	if err := e.sessionStore.SaveMeta(parentMeta); err != nil {
		loop.Close()
		e.aseComms.UnregisterSessionAgent(id)
		return uuid.Nil, err
	}
	parent.AddOffspring(id)
	e.activeSessionAgents[id] = loop
	if e.children[parentID] == nil {
		e.children[parentID] = make(map[uuid.UUID]comms.AgentCommKind)
	}
	e.children[parentID][id] = comms.AgentCommKindLearnFromExperience
	return id, nil
}

func (e *InfaiAgentEngine) countLearningOffspring(parentID uuid.UUID, offsprings []uuid.UUID) int {
	known := e.children[parentID]
	count := 0

	for _, id := range offsprings {
		switch kind, ok := known[id]; ok {
		case true:
			if kind == comms.AgentCommKindLearnFromExperience {
				count++
			}

		case false:
			if meta, err := e.sessionStore.LoadMeta(id); err != nil {
				e.bgLogger.Warn("load offspring meta", "session_id", id, "error", err)
			} else if meta.AgentKind == contracts.ExperienceLoopAgent {
				count++
			}
		}
	}
	return count
}

func (e *InfaiAgentEngine) AEHandleServeLearningRequest(msg *comms.AgentComm) {
	var request memory.LearningRequest
	var resp memory.LearningResult

	if err := json.Unmarshal(msg.Payload, &request); err != nil {
		resp.Err = err.Error()
	} else {
		if answer, err := e.handleLearningRequest(msg.From, request); err != nil {
			resp.Err = err.Error()
		} else {
			resp = answer
		}
	}

	payload, err := json.Marshal(resp)
	if err != nil {
		e.bgLogger.Error("encode learning answer", "session_id", msg.From, "error", err)
		return
	}

	if sendErr := e.aseComms.SendToSessionAgent(e.ctx, msg.From, &comms.AgentComm{
		Kind:     comms.AgentCommKindLearningResult,
		To:       msg.From,
		ReplyFor: msg.ReplyFor,
		Payload:  payload,
	}); sendErr != nil {
		e.bgLogger.Warn("deliver learning answer", "session_id", msg.From, "error", sendErr)
	}
}

func (e *InfaiAgentEngine) handleLearningRequest(sessionID uuid.UUID, request memory.LearningRequest) (memory.LearningResult, error) {
	sess, ok := e.Session(sessionID)
	if !ok {
		return memory.LearningResult{}, errors.New("the session is no longer open")
	}

	meta := sess.Meta()
	if meta.AgentKind != contracts.ExperienceLoopAgent {
		return memory.LearningResult{}, fmt.Errorf("only an %s session can use the learning tools", contracts.ExperienceLoopAgent)
	}

	editor := memory.NewDraftEditor(e.memoryStore, e.memoryIndex.Load(), meta.ProjectID, request.Draft)
	output, err := e.runLearningTool(editor, sess, request)
	if err != nil {
		return memory.LearningResult{}, err
	}

	return memory.LearningResult{
		Output: output, Draft: editor.Draft(), Impacts: editor.Impacts(), Outcome: editor.Outcome(),
	}, nil
}

func (e *InfaiAgentEngine) AEHandleLearningModeQuery(msg *comms.AgentComm) {
	var query comms.LearningModeQuery
	resp := comms.LearningModeQueryResp{Mode: contracts.GuidedLearning}

	err := json.Unmarshal(msg.Payload, &query)
	if err != nil {
		resp.Err = err.Error()
	} else {
		resp.Mode, resp.PastGuidance, err = e.learningModeAndGuidance(msg.From, query.Observed)
		if err != nil {
			resp.Err = err.Error()
		}
	}

	payload, err := json.Marshal(resp)
	if err != nil {
		e.bgLogger.Error("encode learning mode", "session_id", msg.From, "error", err)
		return
	}

	if sendErr := e.aseComms.SendToSessionAgent(e.ctx, msg.From, &comms.AgentComm{
		Kind:     comms.AgentCommKindLearningModeQueryResp,
		To:       msg.From,
		ReplyFor: msg.ReplyFor,
		Payload:  payload,
	}); sendErr != nil {
		e.bgLogger.Warn("deliver learning mode", "session_id", msg.From, "error", sendErr)
	}
}

func (e *InfaiAgentEngine) learningModeAndGuidance(sessionID uuid.UUID, observed string) (contracts.LearningMode, []contracts.PastGuidance, error) {
	sess, ok := e.Session(sessionID)
	if !ok {
		return contracts.GuidedLearning, nil, errors.New("the session is no longer open")
	}

	entries, err := e.memoryStore.LearningJournalEntries(sess.Meta().ProjectID)
	if err != nil {
		return contracts.GuidedLearning, nil, err
	}

	pastGuidance, err := e.semanticSearch.PastGuidance(observed, entries)
	if err != nil {
		return contracts.GuidedLearning, nil, err
	}

	canSelfLearn, err := e.semanticSearch.CanSelfLearn(observed, entries)
	if err != nil || !canSelfLearn {
		return contracts.GuidedLearning, pastGuidance, err
	}
	return contracts.SelfLearning, pastGuidance, nil
}

func (e *InfaiAgentEngine) AEHandleLearnFromExperienceDeclined(msg *comms.AgentComm) {
	var declined comms.LearnFromExperienceDeclined
	if err := json.Unmarshal(msg.Payload, &declined); err != nil {
		e.bgLogger.Error("decode declined learning", "session_id", msg.From, "error", err)
		return
	}
	meta, err := e.sessionStore.LoadMeta(msg.From)
	if err != nil {
		e.bgLogger.Error("load session of declined learning", "session_id", msg.From, "error", err)
		return
	}
	e.recordLearning(meta.ProjectID, store.LearningEntry{
		Outcome: store.LearningDeclined, SessionID: meta.ID, Observed: declined.Observed, Reason: declined.Reason,
	})
}

func (e *InfaiAgentEngine) recordLearning(projectID uuid.UUID, entry store.LearningEntry) {
	entry.Timestamp = time.Now().UTC()
	if err := e.memoryStore.AppendLearning(projectID, entry); err != nil {
		e.bgLogger.Error("record learning", "session_id", entry.SessionID, "outcome", entry.Outcome, "error", err)
	}
}

func (e *InfaiAgentEngine) runLearningTool(editor *memory.DraftEditor, sess *session.InfaiAgentSession, request memory.LearningRequest) (string, error) {
	tc := request.ToolCall
	switch tc.Function.Name {
	case contracts.SearchSimilarMemoriesTool:
		args, err := memory.ParseSearchMemories(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.SearchMemoriesResponse, error) {
			return editor.SearchMemories(args)
		})
	case contracts.SearchSimilarExperiencesTool:
		args, err := memory.ParseSearchExperiences(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.SearchExperiencesResponse, error) {
			return editor.SearchExperiences(args)
		})
	case contracts.GetMemoryTool:
		args, err := memory.ParseGetMemory(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.MemoryResponse, error) {
			return editor.GetMemory(args)
		})
	case contracts.InfoExperienceTool:
		args, err := memory.ParseInfoExperience(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.ExperienceResponse, error) {
			return editor.InfoExperience(args)
		})
	case contracts.GetProjectBriefTool:
		args, err := memory.ParseGetProjectBrief(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.ProjectBriefResponse, error) {
			return editor.GetProjectBrief(args)
		})
	case contracts.UpdateProjectBriefTool:
		args, err := memory.ParseUpdateProjectBrief(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.ProjectBriefResponse, error) {
			return editor.UpdateProjectBrief(args)
		})
	case contracts.AddMemoryTool:
		args, err := memory.ParseAddMemory(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.MemoryResponse, error) {
			return editor.AddMemory(args)
		})
	case contracts.UpdateMemoryTool:
		args, err := memory.ParseUpdateMemory(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.MemoryResponse, error) {
			return editor.UpdateMemory(args)
		})
	case contracts.DeleteMemoryTool:
		args, err := memory.ParseDeleteMemory(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.MemoryResponse, error) {
			return editor.DeleteMemory(args)
		})
	case contracts.AddExperienceTool:
		args, err := memory.ParseAddExperience(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.ExperienceResponse, error) {
			return editor.AddExperience(args)
		})
	case contracts.DeleteExperienceTool:
		args, err := memory.ParseDeleteExperience(tc)
		if err != nil {
			return "", err
		}
		return runLearningCall(e.ctx, tc.Function.Name, 5*time.Second, func() (contracts.ExperienceResponse, error) {
			return editor.DeleteExperience(args)
		})
	case contracts.ConcludeLearningsTool:
		if err := memory.ParseConclude(tc); err != nil {
			return "", err
		}
		draft := editor.Draft()
		return runLearningCall(e.ctx, tc.Function.Name, time.Minute, func() (contracts.ConclusionResponse, error) {
			response, err := editor.Conclude()
			if err != nil {
				return response, err
			}

			if !draft.Empty() {
				meta := sess.Meta()
				e.recordLearning(meta.ProjectID, store.LearningEntry{
					Outcome:     store.LearningSaved,
					Mode:        meta.LearningMode,
					SessionID:   meta.ID,
					Corrections: request.Corrections,
					Observed:    sess.ReportedObservation(),
				})
			}

			e.rebuildMemoryIndex()
			for _, brief := range draft.UpdatedProjectBriefs {
				e.sendProjectBriefUpdate(brief.ProjectID)
			}
			return response, nil
		})
	}
	return "", fmt.Errorf("%s is not a learning tool the engine serves", tc.Function.Name)
}

func runLearningCall[T any](ctx context.Context, tool contracts.ToolType, timeout time.Duration, call func() (T, error)) (string, error) {
	return contracts.RunBounded(ctx, tool, timeout, func() (string, error) {
		answer, err := call()
		if err != nil {
			return "", err
		}
		out, err := json.Marshal(answer)
		if err != nil {
			return "", fmt.Errorf("encode %s answer: %w", tool, err)
		}
		return string(out), nil
	})
}
