package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

var ErrMemoryStoreClosed = errors.New("memory store: closed")

// MemoryState is only safe to read inside MemoryStore.View or a Commit check.
// It keeps what lookups need, not full objects: memories without their body
// and active experiences as ids only. Orphaned experiences stay on disk but
// are invisible to the engine. Full objects come from ReadMemory /
// ReadExperience.
type MemoryState struct {
	memories          map[uuid.UUID]Memory
	activeExperiences map[uuid.UUID]struct{}
	projects          map[uuid.UUID]Project
	briefs            map[uuid.UUID]Brief
	linksFrom         map[uuid.UUID][]Edge
	linksTo           map[uuid.UUID][]Edge
}

func newMemoryState() *MemoryState {
	return &MemoryState{
		memories:          map[uuid.UUID]Memory{},
		activeExperiences: map[uuid.UUID]struct{}{},
		projects:          map[uuid.UUID]Project{},
		briefs:            map[uuid.UUID]Brief{},
		linksFrom:         map[uuid.UUID][]Edge{},
		linksTo:           map[uuid.UUID][]Edge{},
	}
}

// The copy shares edge slices and linksTo: both are replaced, never modified
// in place.
func (st *MemoryState) clone() *MemoryState {
	return &MemoryState{
		memories:          maps.Clone(st.memories),
		activeExperiences: maps.Clone(st.activeExperiences),
		projects:          maps.Clone(st.projects),
		briefs:            maps.Clone(st.briefs),
		linksFrom:         maps.Clone(st.linksFrom),
		linksTo:           st.linksTo,
	}
}

func (st *MemoryState) indexLinksTo() {
	st.linksTo = map[uuid.UUID][]Edge{}
	for _, edges := range st.linksFrom {
		for _, e := range edges {
			st.linksTo[e.To] = append(st.linksTo[e.To], e)
		}
	}
}

func (st *MemoryState) placement(from uuid.UUID) (Scope, bool) {
	if m, ok := st.memories[from]; ok {
		return m.Scope, true
	}
	if _, ok := st.projects[from]; ok {
		return ProjectScope(from), true
	}
	return "", false
}

func (st *MemoryState) linksStoredIn(scope Scope) []Edge {
	var edges []Edge
	for from, links := range st.linksFrom {
		if s, _ := st.placement(from); s == scope {
			edges = append(edges, links...)
		}
	}
	return edges
}

func (st *MemoryState) hasEvidence(experienceID uuid.UUID) bool {
	return slices.ContainsFunc(st.linksTo[experienceID], func(e Edge) bool { return e.Type == EdgeEvidencedBy })
}

// Memory has an empty Body; MemoryStore.ReadMemory returns the full memory.
func (st *MemoryState) Memory(id uuid.UUID) (Memory, bool) {
	m, ok := st.memories[id]
	return m, ok
}

func (st *MemoryState) Memories() iter.Seq[Memory] {
	return maps.Values(st.memories)
}

func (st *MemoryState) HasExperience(id uuid.UUID) bool {
	_, ok := st.activeExperiences[id]
	return ok
}

func (st *MemoryState) ExperienceIDs() iter.Seq[uuid.UUID] {
	return maps.Keys(st.activeExperiences)
}

func (st *MemoryState) Project(id uuid.UUID) (Project, bool) {
	p, ok := st.projects[id]
	return p, ok
}

func (st *MemoryState) Projects() iter.Seq[Project] {
	return maps.Values(st.projects)
}

func (st *MemoryState) Brief(projectID uuid.UUID) (Brief, bool) {
	b, ok := st.briefs[projectID]
	return b, ok
}

func (st *MemoryState) LinksFrom(id uuid.UUID) []Edge {
	return slices.Clone(st.linksFrom[id])
}

func (st *MemoryState) LinksTo(id uuid.UUID) []Edge {
	return slices.Clone(st.linksTo[id])
}

// MemoryStore is the single writer of the memory folder.
type MemoryStore struct {
	root string

	mu     sync.RWMutex
	state  *MemoryState
	closed bool
	// A commit whose rollback also failed leaves the disk out of sync with
	// state; writes stay refused until startup replays the journal.
	broken error
}

func OpenMemoryStore(root string) (*MemoryStore, error) {
	for _, rel := range []string{
		memoriesRel,
		experiencesRel,
		orphanedRel,
		filepath.Join(mappingsRel, string(SharedScope)),
		jobsRel,
	} {
		if err := EnsureDir(filepath.Join(root, rel)); err != nil {
			return nil, err
		}
	}
	s := &MemoryStore{root: root}
	if err := s.recoverJobs(); err != nil {
		return nil, err
	}
	st, err := s.load()
	if err != nil {
		return nil, err
	}
	s.state = st
	return s, nil
}

func (s *MemoryStore) path(rel string) string {
	return filepath.Join(s.root, rel)
}

func (s *MemoryStore) recoverJobs() error {
	entries, err := os.ReadDir(s.path(jobsRel))
	if err != nil {
		return fmt.Errorf("memory store: read jobs: %w", err)
	}
	for _, e := range entries {
		dir := filepath.Join(jobsRel, e.Name())
		j, err := s.readJournal(dir)
		if err != nil {
			return err
		}
		if j != nil {
			if err := s.rollback(j); err != nil {
				return fmt.Errorf("memory store: roll back job %s: %w", e.Name(), err)
			}
		}
		if err := os.RemoveAll(s.path(dir)); err != nil {
			return fmt.Errorf("memory store: sweep job %s: %w", e.Name(), err)
		}
	}
	return nil
}

func (s *MemoryStore) load() (*MemoryState, error) {
	st := newMemoryState()

	memories, err := s.loadMemories()
	if err != nil {
		return nil, err
	}
	st.memories = memories

	ids, err := s.listObjectIDs(experiencesRel)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		st.activeExperiences[id] = struct{}{}
	}

	scopes, err := os.ReadDir(s.path(mappingsRel))
	if err != nil {
		return nil, fmt.Errorf("memory store: read mappings: %w", err)
	}
	var edges []Edge
	for _, d := range scopes {
		scope := Scope(d.Name())
		if !d.IsDir() || !scope.Valid() {
			continue
		}
		if pid, ok := scope.ProjectID(); ok {
			if err := s.loadProject(st, pid); err != nil {
				return nil, err
			}
		}
		rel := scopeFileRel(scope, edgesFileName)
		data, err := os.ReadFile(s.path(rel))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("memory store: %s: %w", rel, err)
		}
		scoped, err := decodeEdges(data)
		if err != nil {
			return nil, fmt.Errorf("memory store: %s: %w", rel, err)
		}
		edges = append(edges, scoped...)
	}
	for _, e := range edges {
		// Links from a missing memory are leftovers of a hand edit: retire
		// deletes them anyway.
		if _, ok := st.placement(e.From); ok {
			st.linksFrom[e.From] = append(st.linksFrom[e.From], e)
		}
	}
	st.indexLinksTo()
	return st, nil
}

func (s *MemoryStore) listObjectIDs(dir string) ([]uuid.UUID, error) {
	entries, err := os.ReadDir(s.path(dir))
	if err != nil {
		return nil, fmt.Errorf("memory store: read %s: %w", dir, err)
	}
	var ids []uuid.UUID
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if e.IsDir() || !ok {
			continue
		}
		if id, err := uuid.Parse(name); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// File opens and YAML parsing dominate startup, so they are spread over the
// cores. Each worker fills its own slots, so no lock is needed.
func (s *MemoryStore) loadMemories() (map[uuid.UUID]Memory, error) {
	ids, err := s.listObjectIDs(memoriesRel)
	if err != nil {
		return nil, err
	}

	loaded := make([]Memory, len(ids))
	errs := make([]error, len(ids))
	var claimed atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(ids)) {
		wg.Go(func() {
			for {
				i := int(claimed.Add(1)) - 1 // each index is handed to exactly one worker
				if i >= len(ids) {
					return
				}
				loaded[i], errs[i] = s.readMemoryFile(ids[i])
			}
		})
	}
	wg.Wait()

	memories := make(map[uuid.UUID]Memory, len(ids))
	for i, m := range loaded {
		if errs[i] != nil {
			return nil, errs[i]
		}
		m.Body = ""
		memories[m.ID] = m
	}
	return memories, nil
}

func (s *MemoryStore) readMemoryFile(id uuid.UUID) (Memory, error) {
	rel := memoryRel(id)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return Memory{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	m, err := decodeMemory(data)
	if err != nil {
		return Memory{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	m.ID = id

	if err := checkScope(m.Scope); err != nil {
		return Memory{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	return m, nil
}

func (s *MemoryStore) loadProject(st *MemoryState, id uuid.UUID) error {
	p := Project{ID: id}
	rel := projectFileRel(id, projectFileName)
	data, err := os.ReadFile(s.path(rel))
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &p); err != nil {
			return fmt.Errorf("memory store: %s: %w", rel, err)
		}
		if p.ID != id {
			return fmt.Errorf("memory store: %s: id %s does not match the folder", rel, p.ID)
		}
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("memory store: %s: %w", rel, err)
	}
	st.projects[id] = p

	rel = projectFileRel(id, briefFileName)
	data, err = os.ReadFile(s.path(rel))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("memory store: %s: %w", rel, err)
	}
	b, err := decodeBrief(data)
	if err != nil {
		return fmt.Errorf("memory store: %s: %w", rel, err)
	}
	st.briefs[id] = b
	return nil
}

func (s *MemoryStore) View(fn func(*MemoryState)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.state)
}

// ReadMemory reads the full memory, body included, from disk.
func (s *MemoryStore) ReadMemory(id uuid.UUID) (Memory, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.memories[id]; !ok {
		return Memory{}, fmt.Errorf("memory store: memory %s not found", id)
	}
	return s.readMemoryFile(id)
}

// ReadExperience reads an active experience from disk.
func (s *MemoryStore) ReadExperience(id uuid.UUID) (Experience, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.state.activeExperiences[id]; !ok {
		return Experience{}, fmt.Errorf("memory store: experience %s not found", id)
	}
	rel := experienceRel(id, false)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		return Experience{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	e, err := decodeExperience(data)
	if err != nil {
		return Experience{}, fmt.Errorf("memory store: %s: %w", rel, err)
	}
	if e.ID != id {
		return Experience{}, fmt.Errorf("memory store: %s: id %s does not match the file name", rel, e.ID)
	}
	return e, nil
}

func (s *MemoryStore) writable() error {
	if s.closed {
		return ErrMemoryStoreClosed
	}
	if s.broken != nil {
		return fmt.Errorf("memory store: unusable until restart: %w", s.broken)
	}
	return nil
}

// EnsureProject only uses name when the project has none yet.
func (s *MemoryStore) EnsureProject(id uuid.UUID, name string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return Project{}, err
	}
	if p, ok := s.state.projects[id]; ok && p.Name != "" {
		return p, nil
	}
	return s.writeProject(Project{ID: id, Name: name})
}

func (s *MemoryStore) RenameProject(id uuid.UUID, name string) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return Project{}, err
	}
	if _, ok := s.state.projects[id]; !ok {
		return Project{}, fmt.Errorf("memory store: project %s not found", id)
	}
	return s.writeProject(Project{ID: id, Name: name})
}

func (s *MemoryStore) writeProject(p Project) (Project, error) {
	if p.ID == uuid.Nil || strings.TrimSpace(p.Name) == "" {
		return Project{}, errors.New("memory store: project needs an id and a name")
	}
	data, err := json.Marshal(p)
	if err != nil {
		return Project{}, err
	}
	path := s.path(projectFileRel(p.ID, projectFileName))
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return Project{}, err
	}
	if err := atomicWrite(path, data, 0o600); err != nil {
		return Project{}, fmt.Errorf("memory store: %w", err)
	}
	next := s.state.clone()
	next.projects[p.ID] = p
	s.state = next
	return p, nil
}

func (s *MemoryStore) AppendUsage(scope Scope, events ...UsageEvent) error {
	if err := checkScope(scope); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}
	return appendJSONLines(s.path(scopeFileRel(scope, usageFileName)), events...)
}

// AppendLearning is for jobs that end without a commit; Commit writes its own
// line inside the transaction.
func (s *MemoryStore) AppendLearning(scope Scope, entry LearningEntry) error {
	if err := checkScope(scope); err != nil {
		return err
	}
	if entry.Ts.IsZero() {
		entry.Ts = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}
	return appendJSONLines(s.path(scopeFileRel(scope, learningFileName)), entry)
}

func (s *MemoryStore) CreateJob() (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return uuid.Nil, err
	}
	if err := os.Mkdir(s.path(jobRel(id)), 0o700); err != nil {
		return uuid.Nil, fmt.Errorf("memory store: create job: %w", err)
	}
	return id, nil
}

func (s *MemoryStore) DiscardJob(id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := jobRel(id)
	if _, err := os.Stat(s.path(filepath.Join(dir, journalFileName))); err == nil {
		return fmt.Errorf("memory store: job %s has an unfinished commit; it is rolled back at next startup", id)
	}
	if err := os.RemoveAll(s.path(dir)); err != nil {
		return fmt.Errorf("memory store: discard job: %w", err)
	}
	return nil
}

// Close takes the write lock, so shutdown waits for a running commit.
func (s *MemoryStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
}
