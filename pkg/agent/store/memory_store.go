package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

var errMemoryStoreClosed = errors.New("memory store: closed")

type memoryState struct {
	memories      map[uuid.UUID]MemoryMeta
	experiences   map[uuid.UUID]ExperienceMeta
	projectBriefs map[uuid.UUID]ProjectBriefMeta
	links         map[uuid.UUID]LinkSet
}

func newState() *memoryState {
	return &memoryState{
		memories:      map[uuid.UUID]MemoryMeta{},
		experiences:   map[uuid.UUID]ExperienceMeta{},
		projectBriefs: map[uuid.UUID]ProjectBriefMeta{},
		links:         map[uuid.UUID]LinkSet{},
	}
}

func (st *memoryState) clone() *memoryState {
	links := make(map[uuid.UUID]LinkSet, len(st.links))
	for from, set := range st.links {
		links[from] = maps.Clone(set)
	}
	return &memoryState{
		memories:      maps.Clone(st.memories),
		experiences:   maps.Clone(st.experiences),
		projectBriefs: maps.Clone(st.projectBriefs),
		links:         links,
	}
}

func (st *memoryState) knownTarget(id uuid.UUID) bool {
	if _, ok := st.memories[id]; ok {
		return true
	}
	_, ok := st.experiences[id]
	return ok
}

func (st *memoryState) citedExperiences() *ds.Set[uuid.UUID] {
	cited := ds.NewSet[uuid.UUID]()
	for _, links := range st.links {
		for to, edgeType := range links {
			if edgeType == EdgeEvidencedBy {
				cited.Add(to)
			}
		}
	}
	return cited
}

func (st *memoryState) hasEvidence(experienceID uuid.UUID) bool {
	return st.citedExperiences().Exists(experienceID)
}

func (st *memoryState) removeUncitedExperiences() {
	cited := st.citedExperiences()
	for id := range st.experiences {
		if !cited.Exists(id) {
			delete(st.experiences, id)
		}
	}
}

func cloneMemoryMeta(m MemoryMeta) MemoryMeta {
	m.Triggers = slices.Clone(m.Triggers)
	m.Tags = slices.Clone(m.Tags)
	return m
}

func (st *memoryState) experienceIterator() iter.Seq[ExperienceMeta] {
	return func(yield func(ExperienceMeta) bool) {
		cited := st.citedExperiences()
		for id, meta := range st.experiences {
			if !cited.Exists(id) {
				continue
			}
			if !yield(meta) {
				return
			}
		}
	}
}

func (st *memoryState) Experience(id uuid.UUID) (ExperienceMeta, bool) {
	meta, ok := st.experiences[id]
	return meta, ok
}

func (st *memoryState) ProjectBrief(projectID uuid.UUID) (ProjectBriefMeta, bool) {
	meta, ok := st.projectBriefs[projectID]
	return meta, ok
}

func (s *MemoryStore) ReadProjectBrief(projectID uuid.UUID) (ProjectBrief, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rel := projectBriefFile(projectID)

	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return ProjectBrief{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	brief, err := decodeProjectBrief(data)
	if err != nil {
		return ProjectBrief{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	return brief, nil
}

func (st *memoryState) OutgoingLinks(id uuid.UUID) []Edge {
	links := st.links[id]
	edges := make([]Edge, 0, len(links))
	for to, edgeType := range links {
		edges = append(edges, Edge{From: id, To: to, Type: edgeType})
	}
	sortEdges(edges)
	return edges
}

func (st *memoryState) IncomingLinks(id uuid.UUID) []Edge {
	var edges []Edge
	for from, links := range st.links {
		if edgeType, ok := links[id]; ok {
			edges = append(edges, Edge{From: from, To: id, Type: edgeType})
		}
	}
	sortEdges(edges)
	return edges
}

func (st *memoryState) GetMemory(id uuid.UUID) (MemoryMeta, bool) {
	m, ok := st.memories[id]
	return cloneMemoryMeta(m), ok
}

func (st *memoryState) Memories() iter.Seq[MemoryMeta] {
	return func(yield func(MemoryMeta) bool) {
		for _, m := range st.memories {
			if !yield(cloneMemoryMeta(m)) {
				return
			}
		}
	}
}

// MemoryStore is the single writer of the memory folder.
type MemoryStore struct {
	root   string
	mu     sync.RWMutex
	state  *memoryState
	closed bool
	broken error
}

func OpenMemoryStore(root string) (*MemoryStore, error) {
	for _, rel := range []string{
		memoriesDir,
		experiencesDir,
		projectBriefDir,
		learningJournalDir,
	} {
		if err := EnsureDir(filepath.Join(root, rel)); err != nil {
			return nil, err
		}
	}
	s := &MemoryStore{root: root}
	if err := s.recoverJournal(); err != nil {
		return nil, err
	}
	st, err := s.load()
	if err != nil {
		return nil, err
	}
	s.state = st
	return s, nil
}

// recoverJournal rolls back a commit that did not finish: the journal is written before any target file and removed after all of them, so a leftover journal means the commit did not finish.
func (s *MemoryStore) recoverJournal() error {
	data, err := os.ReadFile(s.path(journalFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}

	pending, err := decodeJSON[journal](data)
	if err != nil {
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}
	if err := pending.validate(); err != nil {
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}

	if err := s.rollback(pending.Entries); err != nil {
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}
	return s.removeJournal()
}

func (s *MemoryStore) path(rel string) string {
	return filepath.Join(s.root, rel)
}

func (s *MemoryStore) loadMemories() (map[uuid.UUID]MemoryMeta, error) {
	ids, err := s.listObjectIDs(memoriesDir)
	if err != nil {
		return nil, err
	}

	memories := make(map[uuid.UUID]MemoryMeta, len(ids))
	for _, id := range ids {
		meta, err := s.readMemoryMeta(id)
		if err != nil {
			return nil, err
		}
		memories[meta.ID] = meta
	}

	return memories, nil
}

func (s *MemoryStore) load() (*memoryState, error) {
	st := newState()

	memories, err := s.loadMemories()
	if err != nil {
		return nil, err
	}
	st.memories = memories

	experienceIDs, err := s.listObjectIDs(experiencesDir)
	if err != nil {
		return nil, err
	}

	for _, id := range experienceIDs {
		meta, err := s.readExperienceMeta(id)
		if err != nil {
			return nil, err
		}
		st.experiences[meta.ID] = meta
	}

	projectBriefIDs, err := s.listObjectIDs(projectBriefDir)
	if err != nil {
		return nil, err
	}

	for _, id := range projectBriefIDs {
		meta, err := s.readProjectBriefMeta(id)
		if err != nil {
			return nil, err
		}
		st.projectBriefs[meta.ProjectID] = meta
	}

	links, err := s.loadLinks()
	if err != nil {
		return nil, err
	}

	for from, set := range links {
		_, isMemory := st.memories[from]
		_, isBrief := st.projectBriefs[from]
		if !isMemory && !isBrief {
			continue
		}

		for to, edgeType := range set {
			if !st.knownTarget(to) {
				continue
			}

			if st.links[from] == nil {
				st.links[from] = LinkSet{}
			}
			st.links[from][to] = edgeType
		}
	}
	return st, nil
}

func (s *MemoryStore) loadLinks() (map[uuid.UUID]LinkSet, error) {
	data, err := os.ReadFile(s.path(edgesFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("memory store: %s: %w", edgesFileName, err)
	}

	links, err := decodeLinks(data)
	if err != nil {
		return nil, fmt.Errorf("memory store: %s: %w", edgesFileName, err)
	}

	return links, nil
}

func (s *MemoryStore) listObjectIDs(dir string) ([]uuid.UUID, error) {
	entries, err := os.ReadDir(s.path(dir))
	if err != nil {
		return nil, fmt.Errorf("memory store: read %s: %w", dir, err)
	}
	var ids []uuid.UUID
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !ok {
			continue
		}
		if id, err := uuid.Parse(name); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *MemoryStore) readExperienceMeta(id uuid.UUID) (ExperienceMeta, error) {
	rel := experienceFile(id)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return ExperienceMeta{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	var meta ExperienceMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return ExperienceMeta{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	return meta, nil
}

func (s *MemoryStore) readProjectBriefMeta(id uuid.UUID) (ProjectBriefMeta, error) {
	rel := projectBriefFile(id)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return ProjectBriefMeta{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	var meta ProjectBriefMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return ProjectBriefMeta{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	return meta, nil
}

func (s *MemoryStore) readMemoryMeta(id uuid.UUID) (MemoryMeta, error) {
	rel := memoryFile(id)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return MemoryMeta{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	var meta MemoryMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return MemoryMeta{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	return meta, nil
}

func (s *MemoryStore) readMemoryFile(id uuid.UUID) (Memory, error) {
	rel := memoryFile(id)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return Memory{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	m, err := decodeMemory(data)
	if err != nil {
		return Memory{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	return m, nil
}

func (s *MemoryStore) Experiences() iter.Seq[ExperienceMeta] {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.state.experienceIterator()
}

func (s *MemoryStore) Experience(id uuid.UUID) (ExperienceMeta, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Experience(id)
}

func (s *MemoryStore) ProjectBrief(projectID uuid.UUID) (ProjectBriefMeta, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.ProjectBrief(projectID)
}

func (s *MemoryStore) OutgoingLinks(id uuid.UUID) []Edge {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.OutgoingLinks(id)
}

func (s *MemoryStore) IncomingLinks(id uuid.UUID) []Edge {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.IncomingLinks(id)
}

func (s *MemoryStore) GetMemory(id uuid.UUID) (MemoryMeta, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.GetMemory(id)
}

func (s *MemoryStore) Memories() iter.Seq[MemoryMeta] {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Memories()
}

func (s *MemoryStore) RetrieveMemory(id uuid.UUID) (Memory, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.memories[id]; !ok {
		return Memory{}, fmt.Errorf("memory store: memory %s not found", id)
	}
	return s.readMemoryFile(id)
}

func (s *MemoryStore) RetrieveExperience(id uuid.UUID) (Experience, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.experiences[id]; !ok {
		return Experience{}, fmt.Errorf("memory store: experience %s not found", id)
	}

	file := experienceFile(id)
	data, err := os.ReadFile(s.path(file))
	if err != nil {
		return Experience{}, fmt.Errorf("memory store: %s: %w", file, err)
	}

	e, err := decodeExperience(data)
	if err != nil {
		return Experience{}, fmt.Errorf("memory store: %s: %w", file, err)
	}

	return e, nil
}

func (s *MemoryStore) writable() error {
	if s.closed {
		return errMemoryStoreClosed
	}
	if s.broken != nil {
		return fmt.Errorf("memory store: unusable until restart: %w", s.broken)
	}
	return nil
}

func (s *MemoryStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}
