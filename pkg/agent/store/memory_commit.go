package store

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

type Change struct {
	Experience        *Experience
	Add               []Memory
	Update            []Memory
	DeleteMemories    []uuid.UUID
	DeleteExperiences []uuid.UUID
	ReplaceLinks      map[uuid.UUID]LinkSet
	ProjectBriefs     []ProjectBrief
}

func (s *MemoryStore) Check(change Change) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	after := s.state.withChange(change)
	if err := validateChange(change, s.state, after); err != nil {
		return fmt.Errorf("memory store: %w", err)
	}
	return nil
}

// Apply validates the whole next state, then commits it as one journaled unit.
func (s *MemoryStore) Apply(change Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}

	after := s.state.withChange(change)
	if err := errors.Join(validateChange(change, s.state, after), validateCitedExperience(change, after)); err != nil {
		return fmt.Errorf("memory store: %w", err)
	}

	plan, err := s.planWrites(change, after)
	if err != nil {
		return err
	}

	if err := s.commit(plan); err != nil {
		return err
	}
	s.state = after
	return nil
}

func (st *memoryState) withChange(change Change) *memoryState {
	after := st.clone()

	if change.Experience != nil {
		after.experiences[change.Experience.ID] = ExperienceMeta{
			ID:       change.Experience.ID,
			Summary:  change.Experience.Summary,
			Keywords: change.Experience.Keywords,
		}
	}

	for _, memory := range change.Add {
		after.memories[memory.ID] = cloneMemoryMeta(memory.MemoryMeta)
	}

	for _, memory := range change.Update {
		after.memories[memory.ID] = cloneMemoryMeta(memory.MemoryMeta)
	}

	for _, brief := range change.ProjectBriefs {
		after.projectBriefs[brief.ProjectID] = ProjectBriefMeta{
			ProjectID: brief.ProjectID,
			Revision:  st.projectBriefs[brief.ProjectID].Revision + 1,
		}
	}

	removed := ds.NewSet[uuid.UUID]()
	for _, id := range change.DeleteMemories {
		delete(after.memories, id)
		delete(after.links, id)
		removed.Add(id)
	}

	for _, id := range change.DeleteExperiences {
		delete(after.experiences, id)
		removed.Add(id)
	}

	for from, links := range after.links {
		for to := range links {
			if removed.Exists(to) {
				delete(links, to)
			}
		}
		if len(links) == 0 {
			delete(after.links, from)
		}
	}

	for from, links := range change.ReplaceLinks {
		if len(links) == 0 {
			delete(after.links, from)
			continue
		}
		after.links[from] = maps.Clone(links)
	}

	after.removeUncitedExperiences()
	return after
}

func validateChange(change Change, before, after *memoryState) error {
	var changeValidationErr []error
	added := ds.NewSet[uuid.UUID]()
	updated := ds.NewSet[uuid.UUID]()
	deletedMemories := ds.NewSet[uuid.UUID]()
	briefed := ds.NewSet[uuid.UUID]()

	if change.Experience != nil {
		if err := change.Experience.Validate(); err != nil {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("experience: %w", err))
		}

		if _, exists := before.experiences[change.Experience.ID]; exists {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("experience %s already exists", change.Experience.ID))
		}
	}

	for i, memory := range change.Add {
		if err := memory.Validate(); err != nil {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("add[%d]: %w", i, err))
		}

		if _, exists := before.memories[memory.ID]; exists {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("add[%d]: memory %s already exists; update it", i, memory.ID))
		}

		if added.Exists(memory.ID) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("add[%d]: memory %s is added twice", i, memory.ID))
		}
		added.Add(memory.ID)
	}

	for i, memory := range change.Update {
		if err := memory.Validate(); err != nil {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("update[%d]: %w", i, err))
		}

		if _, exists := before.memories[memory.ID]; !exists {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("update[%d]: memory %s not found", i, memory.ID))
		}

		if updated.Exists(memory.ID) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("update[%d]: memory %s is updated twice", i, memory.ID))
		}

		if added.Exists(memory.ID) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("update[%d]: memory %s is also added", i, memory.ID))
		}
		updated.Add(memory.ID)
	}

	for i, id := range change.DeleteMemories {
		if _, exists := before.memories[id]; !exists {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("delete_memories[%d]: memory %s not found", i, id))
		}
		if deletedMemories.Exists(id) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("delete_memories[%d]: memory %s is deleted twice", i, id))
		}
		if added.Exists(id) || updated.Exists(id) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("delete_memories[%d]: memory %s is also written", i, id))
		}
		deletedMemories.Add(id)
	}

	deletedExperiences := ds.NewSet[uuid.UUID]()
	for i, id := range change.DeleteExperiences {
		if _, exists := before.experiences[id]; !exists {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("delete_experiences[%d]: experience %s not found", i, id))
		}
		if deletedExperiences.Exists(id) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("delete_experiences[%d]: experience %s is deleted twice", i, id))
		}
		deletedExperiences.Add(id)
	}

	for from := range change.ReplaceLinks {
		if deletedMemories.Exists(from) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("links from %s: the memory is also deleted", from))
		}
	}

	for i, brief := range change.ProjectBriefs {
		if err := checkID("project_id", brief.ProjectID); err != nil {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("briefs[%d]: %w", i, err))
		}
		if err := brief.Validate(); err != nil {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("briefs[%d]: %w", i, err))
		}
		if briefed.Exists(brief.ProjectID) {
			changeValidationErr = append(changeValidationErr, fmt.Errorf("briefs[%d]: project %s is written twice", i, brief.ProjectID))
		}
		briefed.Add(brief.ProjectID)
	}

	for _, from := range linkSourcesToValidate(change) {
		if deletedMemories.Exists(from) {
			continue
		}

		_, isMemory := after.memories[from]
		if !isMemory {
			if _, ok := after.projectBriefs[from]; !ok {
				changeValidationErr = append(changeValidationErr, fmt.Errorf("links from %s: neither a memory nor a brief", from))
				continue
			}
		}

		changeValidationErr = append(changeValidationErr, validateLinks(from, isMemory, after)...)
	}

	if err := validateNoLinkCycles(after); err != nil {
		changeValidationErr = append(changeValidationErr, err)
	}

	return errors.Join(changeValidationErr...)
}

func validateCitedExperience(change Change, after *memoryState) error {
	if change.Experience == nil || after.hasEvidence(change.Experience.ID) {
		return nil
	}
	return fmt.Errorf("experience %s is cited by no memory", change.Experience.ID)
}

func nodeLabel(afterChangePlan *memoryState, id uuid.UUID) string {
	if memory, ok := afterChangePlan.memories[id]; ok {
		return fmt.Sprintf("memory %q", memory.Title)
	}
	if _, ok := afterChangePlan.projectBriefs[id]; ok {
		return fmt.Sprintf("the brief of project %s", id)
	}
	if experience, ok := afterChangePlan.experiences[id]; ok {
		return fmt.Sprintf("experience %q", experience.Summary)
	}
	return id.String()
}

func validateLinks(from uuid.UUID, isMemory bool, afterChangePlan *memoryState) []error {
	name := nodeLabel(afterChangePlan, from)
	var errs []error
	var evidence []uuid.UUID
	generalizes := 0
	links := afterChangePlan.links[from]

	sortedLinks := slices.SortedFunc(maps.Keys(links), compareUUID)

	for _, to := range sortedLinks {
		edgeType := links[to]
		_, targetIsMemory := afterChangePlan.memories[to]
		_, isExperience := afterChangePlan.experiences[to]

		switch edgeType {
		case EdgeEvidencedBy:
			evidence = append(evidence, to)

			switch {
			case !isMemory:
				errs = append(errs, fmt.Errorf("%s: only a memory cites experiences", name))
			case !isExperience:
				errs = append(errs, fmt.Errorf("%s cites experience %s, which does not exist", name, to))
			}

		case EdgeGeneralizes:
			generalizes++
			switch {
			case !isMemory:
				errs = append(errs, fmt.Errorf("%s cannot have a %s link", name, edgeType))
			case to == from:
				errs = append(errs, fmt.Errorf("%s links to itself", name))
			case !targetIsMemory:
				errs = append(errs, fmt.Errorf("%s links to %s, which would not exist", name, to))
			}

		case EdgeBriefSource:
			switch {
			case isMemory:
				errs = append(errs, fmt.Errorf("%s cannot have a brief_source link", name))
			case !targetIsMemory:
				errs = append(errs, fmt.Errorf("%s cites %s, which would not exist", name, to))
			}
		default:
			errs = append(errs, fmt.Errorf("%s has a link of unknown type %q", name, edgeType))
		}
	}

	if generalizes > MaxMemoryGeneralizes {
		errs = append(errs, fmt.Errorf("%s generalizes to %d memories, at most %d", name, generalizes, MaxMemoryGeneralizes))
	}

	if len(evidence) > MaxMemoryEvidence {
		errs = append(errs, fmt.Errorf("%s would have %d experiences, at most %d; merge some of them: %v", name, len(evidence), MaxMemoryEvidence, evidence))
	}

	return errs
}

func compareUUID(left, right uuid.UUID) int { return bytes.Compare(left[:], right[:]) }

// The link graph has three node kinds and three link kinds:
//
//	project brief --brief_source--> memory
//	memory        --evidenced_by--> experience
//	memory        --generalizes-->  memory
//
// Nothing links to a project brief and nothing leaves an experience, so today
// only memory-to-memory links can close a cycle. The walk still covers every
// node and every link kind, so a cycle can never hide in a kind added later.
func validateNoLinkCycles(after *memoryState) error {
	const (
		unvisited = iota
		visiting
		visited
	)

	colour := map[uuid.UUID]int{}
	var path []uuid.UUID

	var walk func(id uuid.UUID) ([]uuid.UUID, bool)
	walk = func(id uuid.UUID) ([]uuid.UUID, bool) {
		colour[id] = visiting
		path = append(path, id)

		targets := slices.SortedFunc(maps.Keys(after.links[id]), compareUUID)
		for _, to := range targets {
			if !isGraphNode(after, to) {
				continue
			}
			switch colour[to] {
			case visiting:
				start := slices.Index(path, to)
				return append(slices.Clone(path[start:]), to), true
			case unvisited:
				if cycle, found := walk(to); found {
					return cycle, true
				}
			}
		}

		path = path[:len(path)-1]
		colour[id] = visited
		return nil, false
	}

	for _, id := range graphNodes(after) {
		if colour[id] != unvisited {
			continue
		}
		cycle, found := walk(id)
		if !found {
			continue
		}
		labels := make([]string, 0, len(cycle))
		for _, member := range cycle {
			labels = append(labels, nodeLabel(after, member))
		}
		return fmt.Errorf("links form a cycle: %s", strings.Join(labels, " -> "))
	}
	return nil
}

func isGraphNode(after *memoryState, id uuid.UUID) bool {
	if _, ok := after.memories[id]; ok {
		return true
	}
	if _, ok := after.projectBriefs[id]; ok {
		return true
	}
	_, ok := after.experiences[id]
	return ok
}

func graphNodes(after *memoryState) []uuid.UUID {
	nodes := ds.NewSet[uuid.UUID]()
	for id := range after.memories {
		nodes.Add(id)
	}
	for id := range after.projectBriefs {
		nodes.Add(id)
	}
	for id := range after.experiences {
		nodes.Add(id)
	}
	ids := nodes.ToSlice()
	slices.SortFunc(ids, compareUUID)
	return ids
}

// linkSourcesToValidate the sources whose links this change can invalidate and that therefore must be re-validated
func linkSourcesToValidate(change Change) []uuid.UUID {
	ids := ds.NewSet[uuid.UUID]()
	for _, memory := range change.Add {
		ids.Add(memory.ID)
	}
	for _, memory := range change.Update {
		ids.Add(memory.ID)
	}
	for id := range change.ReplaceLinks {
		ids.Add(id)
	}
	sources := ids.ToSlice()
	slices.SortFunc(sources, compareUUID)
	return sources
}

type journalEntry struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Before  []byte `json:"before,omitempty"`
	// After   []byte // Not needed as only After->Before (Undo phase)
}

type journal struct {
	Entries []journalEntry `json:"entries"`
}

func (j journal) validate() error {
	for _, entry := range j.Entries {
		if !filepath.IsLocal(entry.Path) {
			return fmt.Errorf("entry path %q escapes the store", entry.Path)
		}
	}
	return nil
}

type fileOp struct {
	Path   string
	Data   []byte
	Delete bool
}

func (s *MemoryStore) planWrites(change Change, afterChangePlan *memoryState) ([]fileOp, error) {
	var plan []fileOp
	write := func(rel string, encode func() ([]byte, error)) error {
		data, err := encode()
		if err != nil {
			return fmt.Errorf("memory store: encode %s: %w", rel, err)
		}
		plan = append(plan, fileOp{Path: rel, Data: data})
		return nil
	}

	if change.Experience != nil {
		rel := experienceFile(change.Experience.ID)
		if err := write(rel, func() ([]byte, error) { return encodeExperience(*change.Experience) }); err != nil {
			return nil, err
		}
	}

	for _, memory := range change.Add {
		rel := memoryFile(memory.ID)
		if err := write(rel, func() ([]byte, error) { return encodeMemory(memory) }); err != nil {
			return nil, err
		}
	}

	for _, memory := range change.Update {
		rel := memoryFile(memory.ID)
		if err := write(rel, func() ([]byte, error) { return encodeMemory(memory) }); err != nil {
			return nil, err
		}
	}

	var deletedExperiences []uuid.UUID
	for id := range s.state.experiences {
		if _, ok := afterChangePlan.experiences[id]; !ok {
			deletedExperiences = append(deletedExperiences, id)
		}
	}

	slices.SortFunc(deletedExperiences, compareUUID)
	for _, id := range deletedExperiences {
		plan = append(plan, fileOp{Path: experienceFile(id), Delete: true})
	}

	for _, id := range change.DeleteMemories {
		plan = append(plan,
			fileOp{Path: memoryFile(id), Delete: true},
			fileOp{Path: memoryUsageFile(id), Delete: true},
		)
	}

	if !linksEqual(s.state.links, afterChangePlan.links) {
		if err := write(edgesFileName, func() ([]byte, error) { return encodeLinks(afterChangePlan.links) }); err != nil {
			return nil, err
		}
	}

	for _, brief := range change.ProjectBriefs {
		rel := projectBriefFile(brief.ProjectID)
		brief.Revision = afterChangePlan.projectBriefs[brief.ProjectID].Revision
		if err := write(rel, func() ([]byte, error) { return encodeProjectBrief(brief) }); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// commit leaves a commit.json it cannot remove in place: the apply stood, and the next start rolls that commit back.
func (s *MemoryStore) commit(plan []fileOp) error {
	if len(plan) == 0 {
		return nil
	}

	entries, err := s.beforeImages(plan)
	if err != nil {
		return err
	}

	data, err := marshalJSON(journal{Entries: entries})
	if err != nil {
		return fmt.Errorf("memory store: encode %s: %w", journalFileName, err)
	}

	if err := AtomicWrite(s.path(journalFileName), data, 0o600); err != nil {
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}

	if err := syncDir(s.root); err != nil {
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}

	for i, op := range plan {
		if op.Delete {
			if err := os.Remove(s.path(op.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return s.abortCommit(entries[:i], fmt.Errorf("%s: %w", op.Path, err))
			}
			continue
		}
		if err := s.writeObject(op.Path, op.Data); err != nil {
			return s.abortCommit(entries[:i], fmt.Errorf("%s: %w", op.Path, err))
		}
	}

	if err := s.syncPlanDirs(plan); err != nil {
		s.broken = fmt.Errorf("commit applied, directories not synced: %w", err)
		return s.broken
	}

	if err := s.removeJournal(); err != nil {
		s.broken = fmt.Errorf("commit applied, journal not removed: %w", err)
		return s.broken
	}
	return nil
}

func (s *MemoryStore) beforeImages(plan []fileOp) ([]journalEntry, error) {
	entries := make([]journalEntry, 0, len(plan))
	for _, op := range plan {
		entry := journalEntry{Path: op.Path}
		data, err := os.ReadFile(s.path(op.Path))
		switch {
		case err == nil:
			entry.Existed = true
			entry.Before = data
		case !errors.Is(err, os.ErrNotExist):
			return nil, fmt.Errorf("memory store: read %s: %w", op.Path, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (s *MemoryStore) abortCommit(entries []journalEntry, commitErr error) error {
	if rollbackErr := s.rollback(entries); rollbackErr != nil {
		s.broken = fmt.Errorf("rollback after %w: %w", commitErr, rollbackErr)
		return errors.Join(fmt.Errorf("memory store: commit failed: %w", commitErr), rollbackErr)
	}
	if err := s.removeJournal(); err != nil {
		s.broken = fmt.Errorf("rolled back, journal not removed: %w", err)
		return errors.Join(fmt.Errorf("memory store: commit failed and was rolled back: %w", commitErr), s.broken)
	}
	return fmt.Errorf("memory store: commit failed and was rolled back: %w", commitErr)
}

func (s *MemoryStore) rollback(entries []journalEntry) error {
	var problems []error
	dirs := ds.NewSet[string]()
	for _, entry := range slices.Backward(entries) {
		path := s.path(entry.Path)
		if !entry.Existed {
			err := os.Remove(path)
			switch {
			case err == nil:
				dirs.Add(filepath.Dir(path))
			case !errors.Is(err, os.ErrNotExist):
				problems = append(problems, fmt.Errorf("memory store: remove %s: %w", entry.Path, err))
			}
			continue
		}
		if err := AtomicWrite(path, entry.Before, 0o600); err != nil {
			problems = append(problems, fmt.Errorf("memory store: restore %s: %w", entry.Path, err))
			continue
		}
		dirs.Add(filepath.Dir(path))
	}
	if err := syncDirs(dirs); err != nil {
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}

func (s *MemoryStore) syncPlanDirs(plan []fileOp) error {
	dirs := ds.NewSet[string]()
	for _, op := range plan {
		dirs.Add(filepath.Dir(s.path(op.Path)))
	}
	return syncDirs(dirs)
}

func syncDirs(dirs *ds.Set[string]) error {
	var problems []error
	for _, dir := range dirs.ToSlice() {
		if err := syncDir(dir); err != nil {
			problems = append(problems, fmt.Errorf("memory store: sync %s: %w", dir, err))
		}
	}
	return errors.Join(problems...)
}

func (s *MemoryStore) removeJournal() error {
	if err := os.Remove(s.path(journalFileName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("memory store: %s: %w", journalFileName, err)
	}
	if err := syncDir(s.root); err != nil {
		return fmt.Errorf("memory store: sync %s: %w", s.root, err)
	}
	return nil
}

func (s *MemoryStore) writeObject(rel string, data []byte) error {
	path := s.path(rel)
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	return AtomicWrite(path, data, 0o600)
}
