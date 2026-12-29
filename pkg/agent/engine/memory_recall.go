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

func (e *InfaiAgentEngine) rebuildMemoryIndex() {
	e.rebuildMu.Lock()
	defer e.rebuildMu.Unlock()

	e.memoryIndex.Store(&memory.Indexes{
		Memories:    memory.NewIndex(e.memoryStore),
		Experiences: memory.NewExperienceIndex(e.memoryStore.Experiences()),
		Semantic:    e.semanticSearch,
	})
}

func (e *InfaiAgentEngine) prepareSemanticSearch() {
	if err := e.semanticSearch.Prepare(e.ctx); err != nil {
		e.bgLogger.Warn("semantic search unavailable, using BM25", "error", err)
		return
	}
	e.bgLogger.Info("semantic search is ready")
}

func (e *InfaiAgentEngine) unchangedMemoryIDs(injected map[uuid.UUID]contracts.RecalledMemory) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(injected))
	for id, recalled := range injected {
		stored, ok := e.memoryStore.GetMemory(id)
		if ok &&
			stored.Title == recalled.Title &&
			stored.Description == recalled.Description &&
			stored.Condition == recalled.Condition &&
			stored.Exception == recalled.Exception {
			ids = append(ids, id)
		}
	}
	return ids
}

func (e *InfaiAgentEngine) recallFor(ctx context.Context, sessionID, project uuid.UUID, text string, ignoreMemoryIDs []uuid.UUID) *contracts.MemoryRecall {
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
		done <- e.memoryIndex.Load().Memories.Recall(memory.Query{
			Text:            text,
			Project:         project,
			Limit:           memory.AutoInjectLimit,
			IgnoreMemoryIDs: ignoreMemoryIDs,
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

func (e *InfaiAgentEngine) recordRecallUsage(event store.UsageEvent, recall *contracts.MemoryRecall) {
	if recall == nil {
		return
	}

	ids := make([]uuid.UUID, 0, len(recall.Memories))
	for _, recalled := range recall.Memories {
		ids = append(ids, recalled.ID)
	}
	e.recordUsage(event, ids...)
}

func (e *InfaiAgentEngine) recordUsage(event store.UsageEvent, ids ...uuid.UUID) {
	if err := e.memoryStore.RecordUsage(event, ids...); err != nil {
		e.bgLogger.Warn("record memory usage", "event", event, "error", err)
	}
}
