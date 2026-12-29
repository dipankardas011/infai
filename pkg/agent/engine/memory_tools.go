package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

func (e *InfaiAgentEngine) AEHandleServeMemoryRequest(msg *comms.AgentComm) {
	var request comms.MemoryRequest
	if err := json.Unmarshal(msg.Payload, &request); err != nil {
		e.bgLogger.Error("decode memory request", "session_id", msg.From, "error", err)
		return
	}

	output, err := e.handleMemoryRequest(msg.From, request)

	answer := comms.MemoryResult{Output: output}
	if err != nil {
		answer = comms.MemoryResult{Err: err.Error()}
	}
	payload, marshalErr := json.Marshal(answer)
	if marshalErr != nil {
		e.bgLogger.Error("encode memory answer", "session_id", msg.From, "error", marshalErr)
		return
	}
	if sendErr := e.aseComms.SendToSessionAgent(e.ctx, msg.From, &comms.AgentComm{
		Kind:     comms.AgentCommKindMemoryResult,
		To:       msg.From,
		ReplyFor: msg.ReplyFor,
		Payload:  payload,
	}); sendErr != nil {
		e.bgLogger.Warn("deliver memory answer", "session_id", msg.From, "error", sendErr)
	}
}

func (e *InfaiAgentEngine) handleMemoryRequest(sessionID uuid.UUID, request comms.MemoryRequest) (string, error) {
	sess, ok := e.Session(sessionID)
	if !ok {
		return "", errors.New("the session is no longer open")
	}
	meta := sess.Meta()
	switch {
	case request.Recall != nil:
		return contracts.RunBounded(e.ctx, contracts.RecallMemoriesTool, 10*time.Second, func() (string, error) {
			return e.recallMemories(*request.Recall, meta.ProjectID)
		})
	case request.Inspect != nil:
		return contracts.RunBounded(e.ctx, contracts.InspectMemoryTool, 10*time.Second, func() (string, error) {
			return e.inspectMemory(*request.Inspect, meta.ProjectID)
		})
	}
	return "", errors.New("empty memory request")
}

func (e *InfaiAgentEngine) recallMemories(args comms.RecallMemories, project uuid.UUID) (string, error) {
	limit := memory.RecallLimit
	if args.Limit > 0 {
		limit = min(args.Limit, memory.RecallLimit)
	}
	reach := memory.OwnProject
	if args.AllProjects {
		reach = memory.OwnProjectFirst
	}
	recall := e.memoryIndex.Load().SearchMemories(memory.Query{
		Text:    args.Query,
		Project: project,
		Reach:   reach,
		Limit:   limit,
	}).MemoryRecall()
	if recall == nil {
		return "no memories matched", nil
	}

	out, err := recall.XML()
	if err != nil {
		return "", err
	}
	e.recordRecallUsage(store.MemoryRecalled, recall)
	return out, nil
}

func (e *InfaiAgentEngine) inspectMemory(args comms.InspectMemory, project uuid.UUID) (string, error) {
	mem, err := e.memoryStore.RetrieveMemory(args.ID)
	if err != nil {
		return "", fmt.Errorf("%w; find the id with recall_memories first", err)
	}

	view := memory.Inspect{Memory: mem}
	view.Links, view.InBrief = memory.MemoryLinks(e.memoryStore, mem.ID, project)

	out, err := view.XML()
	if err != nil {
		return "", err
	}
	e.recordUsage(store.MemoryOpened, mem.ID)
	return out, nil
}
