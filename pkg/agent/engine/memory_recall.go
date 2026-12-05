package engine

import (
	"context"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

const recallBudget = 2 * time.Second

// rebuildMemoryIndex swaps in a fresh index; call it after every memory commit.
func (e *InfaiAgentEngine) rebuildMemoryIndex() {
	e.memoryStore.View(func(st *store.MemoryState) { e.memoryIndex.Store(memory.NewIndex(st)) })
}

// recallFor never holds the message back: on timeout or panic it is sent
// without memories.
func (e *InfaiAgentEngine) recallFor(ctx context.Context, sessionID, project uuid.UUID, text string) *contracts.MemoryRecall {
	ctx, cancel := context.WithTimeout(ctx, recallBudget)
	defer cancel()

	done := make(chan *contracts.MemoryRecall, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				e.bgLogger.Error("memory recall panicked", "session_id", sessionID, "panic", p)
				done <- nil
			}
		}()
		done <- e.memoryIndex.Load().Recall(memory.Query{
			Text:    text,
			Project: project,
			Limit:   memory.AutoInjectLimit,
		}).MemoryRecall()
	}()

	select {
	case recall := <-done:
		return recall
	case <-ctx.Done():
		e.bgLogger.Warn("memory recall skipped", "session_id", sessionID, "error", ctx.Err())
		return nil
	}
}

// recordMemoryInjectedForStats writes to the usage log of the scope the session works in.
func (e *InfaiAgentEngine) recordMemoryInjectedForStats(sessionID, project uuid.UUID, recall *contracts.MemoryRecall) {
	scope := store.SharedScope
	if project != uuid.Nil {
		scope = store.ProjectScope(project)
	}
	now := time.Now().UTC()
	events := make([]store.UsageEvent, 0, len(recall.Memories))
	for _, m := range recall.Memories {
		events = append(events, store.UsageEvent{Ts: now, MemoryID: m.ID, SessionID: sessionID, Event: store.UsageInjected})
	}
	if err := e.memoryStore.AppendUsage(scope, events...); err != nil {
		e.bgLogger.Warn("record injected memories", "session_id", sessionID, "error", err)
	}
}
