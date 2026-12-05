package memory

import (
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/store"
)

// MemoryRecall is the snapshot a human message carries, or nil when nothing
// passed the gate.
func (r Result) MemoryRecall() *contracts.MemoryRecall {
	if len(r.Hits) == 0 {
		return nil
	}
	recall := &contracts.MemoryRecall{Memories: make([]contracts.RecalledMemory, 0, len(r.Hits)), More: r.More}
	for _, h := range r.Hits {
		recall.Memories = append(recall.Memories, contracts.RecalledMemory{
			ID:          h.Memory.ID,
			Scope:       scopeLabel(h),
			Matched:     h.Matched,
			BroaderOf:   h.Via,
			Title:       h.Memory.Title,
			Description: h.Memory.Description,
			Condition:   h.Memory.Condition,
			Exception:   h.Memory.Exception,
		})
	}
	return recall
}

func scopeLabel(h Hit) string {
	switch {
	case h.OtherProject:
		return "other-project"
	case h.Memory.Scope == store.SharedScope:
		return "shared"
	}
	return "project"
}
