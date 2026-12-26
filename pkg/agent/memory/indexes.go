package memory

// Indexes is one snapshot of both indexes, swapped together after a commit so
// a reader never pairs a new memory index with an old experience index. Each
// keeps its own BM25 statistics: experiences are long free text and would skew
// memory recall's calibrated thresholds.
type Indexes struct {
	Memories    *MemoryIndex
	Experiences *ExperienceIndex
	Semantic    *SemanticSearch
}

func (ix *Indexes) SearchMemories(q Query) Result {
	if ix.Semantic.isReady() {
		hits, err := ix.Semantic.memories(q)
		if err == nil {
			return Result{Hits: hits}
		}
		ix.Semantic.logger.Warn("semantic search of memories failed, using BM25", "error", err)
	}
	return ix.Memories.Recall(q)
}

func (ix *Indexes) SearchExperiences(text string, limit int) ExperienceResult {
	if ix.Semantic.isReady() {
		hits, err := ix.Semantic.experiences(text, limit)
		if err == nil {
			return ExperienceResult{Hits: hits}
		}
		ix.Semantic.logger.Warn("semantic search of experiences failed, using BM25", "error", err)
	}
	return ix.Experiences.Search(text, limit)
}
