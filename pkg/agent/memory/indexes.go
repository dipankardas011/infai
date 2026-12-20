package memory

// Indexes is one snapshot of both indexes, swapped together after a commit so
// a reader never pairs a new memory index with an old experience index. Each
// keeps its own BM25 statistics: experiences are long free text and would skew
// memory recall's calibrated thresholds.
type Indexes struct {
	Memories    *MemoryIndex
	Experiences *ExperienceIndex
}
