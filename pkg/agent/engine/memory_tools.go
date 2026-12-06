package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

var errLearnNotAvailable = errors.New("learn_from_experience is not available yet")

// serveInboundMemoryRequest answers one memory tool call, off the comms loop so a store read
// never holds up another session's message.
func (e *InfaiAgentEngine) serveInboundMemoryRequest(msg *comms.AgentComm) {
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
	project := sess.Meta().ProjectID

	switch {
	case request.Recall != nil:
		return e.recallMemories(*request.Recall, project)
	case request.Inspect != nil:
		return e.inspectMemory(sessionID, *request.Inspect, project)
	case request.Learn != nil:
		return "", errLearnNotAvailable
	}
	return "", errors.New("empty memory request")
}

func (e *InfaiAgentEngine) recallMemories(args comms.RecallMemories, project uuid.UUID) (string, error) {
	limit := memory.RecallLimit
	if args.Limit > 0 {
		limit = min(args.Limit, memory.RecallLimit)
	}
	recall := e.memoryIndex.Load().Recall(memory.Query{
		Text:        args.Query,
		Project:     project,
		AllProjects: args.AllProjects,
		Limit:       limit,
	}).MemoryRecall()
	if recall == nil {
		return "no memories matched", nil
	}
	return recall.XML()
}

func (e *InfaiAgentEngine) inspectMemory(sessionID uuid.UUID, args comms.InspectMemory, project uuid.UUID) (string, error) {
	mem, err := e.memoryStore.ReadMemory(args.ID)
	if err != nil {
		return "", fmt.Errorf("%w; find the id with recall_memories first", err)
	}

	view := memory.Inspect{Memory: mem}
	e.memoryStore.View(func(st *store.MemoryState) {
		view.Links, view.InBrief = memoryLinks(st, mem.ID, project)
	})

	out, err := view.XML()
	if err != nil {
		return "", err
	}
	scope := store.SharedScope
	if project != uuid.Nil {
		scope = store.ProjectScope(project)
	}
	event := store.UsageEvent{Ts: time.Now().UTC(), MemoryID: mem.ID, SessionID: sessionID, Event: store.UsageInspected}
	if err := e.memoryStore.AppendUsage(scope, event); err != nil {
		e.bgLogger.Warn("record inspected memory", "session_id", sessionID, "error", err)
	}
	return out, nil
}

var linkOrder = map[string]int{"broader": 0, "narrower": 1, "related": 2}

func memoryLinks(st *store.MemoryState, id, project uuid.UUID) (links []memory.Link, inBrief bool) {
	related := ds.NewSet[uuid.UUID]()

	addEdge := func(relation string, other uuid.UUID) {
		if relation == "related" {
			if related.Exists(other) {
				return
			}
			related.Add(other)
		}
		link := memory.Link{Relation: relation, ID: other}
		if m, ok := st.GetMemory(other); ok {
			link.Title = m.Title
		}
		links = append(links, link)
	}

	for _, edge := range st.LinksFrom(id) {
		switch edge.Type {
		case store.EdgeGeneralizes:
			addEdge("broader", edge.To)
		case store.EdgeRelated:
			addEdge("related", edge.To)
		}
	}

	for _, edge := range st.LinksTo(id) {
		switch edge.Type {
		case store.EdgeGeneralizes:
			addEdge("narrower", edge.From)
		case store.EdgeRelated:
			addEdge("related", edge.From)
		case store.EdgeBriefSource:
			inBrief = inBrief || edge.From == project
		}
	}

	slices.SortStableFunc(links, func(a, b memory.Link) int { return linkOrder[a.Relation] - linkOrder[b.Relation] })
	return links, inBrief
}
