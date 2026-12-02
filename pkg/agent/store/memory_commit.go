package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

// ChangeSet is one learning job. Memories are written in full: a new id
// creates, an existing id refines in place.
type ChangeSet struct {
	JobID      uuid.UUID
	Experience Experience
	Memories   []Memory
	Retire     []uuid.UUID
	// Each key's whole outgoing link set is replaced; keys not listed keep
	// their links.
	ReplaceLinks map[uuid.UUID][]Edge
	Brief        *BriefChange
	SessionScope Scope
	Learning     LearningEntry // ExperienceID is filled in by Commit
}

type BriefChange struct {
	ProjectID uuid.UUID
	Text      string
}

type fileOpKind string

const (
	opWrite  fileOpKind = "write"
	opDelete fileOpKind = "delete"
	opMove   fileOpKind = "move"
)

// Paths are relative to the memory root.
type fileOp struct {
	Kind     fileOpKind `json:"kind"`
	Path     string     `json:"path"`
	MoveFrom string     `json:"move_from,omitempty"`
	Staged   string     `json:"staged,omitempty"`

	data []byte
}

type fileBackup struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Copy    string `json:"copy,omitempty"`
}

// Once commit.json exists, the job either finishes (journal removed) or is
// rolled back from Backups, never left half applied.
type commitJournal struct {
	JobID   uuid.UUID    `json:"job_id"`
	Ops     []fileOp     `json:"ops"`
	Backups []fileBackup `json:"backups"`
}

// Commit applies cs all-or-nothing. check runs under the commit lock before
// anything is written and its error is returned as is (layer-2 checks 4 and
// 6). §.agents/design/memory.md 8.10
func (s *MemoryStore) Commit(cs ChangeSet, check func(*MemoryState) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}
	if cs.JobID == uuid.Nil {
		return errors.New("memory store: commit needs a job id")
	}
	dir := jobRel(cs.JobID)
	if _, err := os.Stat(s.path(dir)); err != nil {
		return fmt.Errorf("memory store: job %s: %w", cs.JobID, err)
	}
	if check != nil {
		if err := check(s.state); err != nil {
			return err
		}
	}

	next, ops, err := s.plan(cs)
	if err != nil {
		return fmt.Errorf("memory store: %w", err)
	}
	j, err := s.stage(dir, cs.JobID, ops)
	if err != nil {
		s.unstage(dir)
		return fmt.Errorf("memory store: stage commit: %w", err)
	}
	if err := s.apply(j); err != nil {
		if rbErr := s.rollback(j); rbErr != nil {
			s.broken = errors.Join(err, rbErr)
			return fmt.Errorf("memory store: commit failed and rollback failed: %w", s.broken)
		}
		s.unstage(dir)
		return fmt.Errorf("memory store: commit rolled back: %w", err)
	}
	s.state = next
	// The journal is already gone; a leftover folder is swept at startup.
	_ = os.RemoveAll(s.path(dir))
	return nil
}

// Ops come back in apply order: objects, mappings, deletions, orphan moves.
func (s *MemoryStore) plan(cs ChangeSet) (*MemoryState, []fileOp, error) {
	cur := s.state
	next := cur.clone()

	if err := checkScope(cs.SessionScope); err != nil {
		return nil, nil, fmt.Errorf("session scope: %w", err)
	}

	newExp := cs.Experience
	if err := newExp.Validate(); err != nil {
		return nil, nil, fmt.Errorf("experience: %w", err)
	}
	if err := checkProjectKnown(next, newExp.Scope); err != nil {
		return nil, nil, fmt.Errorf("experience: %w", err)
	}

	if _, ok := cur.activeExperiences[newExp.ID]; ok {
		return nil, nil, fmt.Errorf("experience %s already exists", newExp.ID)
	}
	next.activeExperiences[newExp.ID] = struct{}{}

	relinked := ds.NewSet[uuid.UUID]()
	for i, m := range cs.Memories {
		if err := m.Validate(); err != nil {
			return nil, nil, fmt.Errorf("memories[%d]: %w", i, err)
		}

		if err := checkProjectKnown(next, m.Scope); err != nil {
			return nil, nil, fmt.Errorf("memories[%d]: %w", i, err)
		}

		if relinked.Exists(m.ID) {
			return nil, nil, fmt.Errorf("memories[%d]: %s written twice", i, m.ID)
		}

		relinked.Add(m.ID)
		inState := m
		inState.Body = ""
		next.memories[m.ID] = inState
	}

	retired := ds.NewSet[uuid.UUID]()
	for i, id := range cs.Retire {
		if _, ok := cur.memories[id]; !ok {
			return nil, nil, fmt.Errorf("retire[%d]: memory %s not found", i, id)
		}
		if retired.Exists(id) {
			return nil, nil, fmt.Errorf("retire[%d]: memory %s is listed twice", i, id)
		}
		if relinked.Exists(id) {
			return nil, nil, fmt.Errorf("retire[%d]: memory %s is also in Memories; a memory is either written or retired, not both", i, id)
		}

		relinked.Add(id)
		retired.Add(id)
		delete(next.memories, id)
		delete(next.linksFrom, id)
	}
	for from, edges := range cs.ReplaceLinks {
		if retired.Exists(from) {
			return nil, nil, fmt.Errorf("links from %s: the memory is retired", from)
		}
		if err := checkLinks(next, from, edges); err != nil {
			return nil, nil, fmt.Errorf("links from %s: %w", from, err)
		}
		if len(edges) == 0 {
			delete(next.linksFrom, from)
		} else {
			next.linksFrom[from] = slices.Clone(edges)
		}
		relinked.Add(from)
	}

	var briefChanged bool
	if b := cs.Brief; b != nil {
		if _, ok := next.projects[b.ProjectID]; !ok {
			return nil, nil, fmt.Errorf("brief: project %s not found", b.ProjectID)
		}
		text := strings.TrimSpace(b.Text)
		if err := checkText("brief", text, MaxBrief, true); err != nil {
			return nil, nil, err
		}
		// An unchanged resubmission only revalidates its sources.
		if old, ok := cur.briefs[b.ProjectID]; !ok || old.Text != text {
			next.briefs[b.ProjectID] = Brief{Revision: old.Revision + 1, Text: text}
			briefChanged = true
		}
	}
	next.indexLinksTo()

	var moves []fileOp
	for id := range next.activeExperiences {
		if next.hasEvidence(id) {
			continue
		}
		if id != newExp.ID { // the new one is written straight into orphaned/
			moves = append(moves, fileOp{Kind: opMove, MoveFrom: experienceRel(id, false), Path: experienceRel(id, true)})
		}
		delete(next.activeExperiences, id)
	}
	sort.Slice(moves, func(i, j int) bool { return moves[i].Path < moves[j].Path })

	var ops []fileOp
	write := func(rel string, data []byte, err error) error {
		if err != nil {
			return fmt.Errorf("encode %s: %w", rel, err)
		}
		ops = append(ops, fileOp{Kind: opWrite, Path: rel, data: data})
		return nil
	}

	data, err := encodeExperience(newExp)
	_, newExpActive := next.activeExperiences[newExp.ID]
	if err := write(experienceRel(newExp.ID, !newExpActive), data, err); err != nil {
		return nil, nil, err
	}
	for _, m := range cs.Memories {
		data, err := encodeMemory(m)
		if err := write(memoryRel(m.ID), data, err); err != nil {
			return nil, nil, err
		}
	}

	scopes := ds.NewSet[Scope]()
	for _, id := range relinked.ToSlice() {
		if sc, ok := cur.placement(id); ok {
			scopes.Add(sc)
		}
		if sc, ok := next.placement(id); ok {
			scopes.Add(sc)
		}
	}
	sortedScopes := scopes.ToSlice()
	slices.Sort(sortedScopes)
	for _, sc := range sortedScopes {
		data, err := encodeEdges(next.linksStoredIn(sc))
		if err := write(scopeFileRel(sc, edgesFileName), data, err); err != nil {
			return nil, nil, err
		}
	}

	if briefChanged {
		pid := cs.Brief.ProjectID
		data, err := encodeBrief(next.briefs[pid])
		if err := write(projectFileRel(pid, briefFileName), data, err); err != nil {
			return nil, nil, err
		}
	}

	learningRel := scopeFileRel(cs.SessionScope, learningFileName)
	data, err = s.appendedLearning(learningRel, cs.Learning, newExp.ID)
	if err := write(learningRel, data, err); err != nil {
		return nil, nil, err
	}

	for _, id := range cs.Retire {
		ops = append(ops, fileOp{Kind: opDelete, Path: memoryRel(id)})
	}
	ops = append(ops, moves...)
	return next, ops, nil
}

// The whole file goes through the journal so the line rolls back with the job.
func (s *MemoryStore) appendedLearning(rel string, entry LearningEntry, expID uuid.UUID) ([]byte, error) {
	entry.ExperienceID = &expID
	if entry.Ts.IsZero() {
		entry.Ts = time.Now().UTC()
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}
	old, err := os.ReadFile(s.path(rel))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(old) > 0 && old[len(old)-1] != '\n' {
		old = append(old, '\n')
	}
	return append(append(old, line...), '\n'), nil
}

func checkProjectKnown(st *MemoryState, scope Scope) error {
	if pid, ok := scope.ProjectID(); ok {
		if _, known := st.projects[pid]; !known {
			return fmt.Errorf("scope %s: project not found", scope)
		}
	}
	return nil
}

// Memory targets may be missing: a link to a retired memory stays until its
// dependent is reviewed.
func checkLinks(next *MemoryState, from uuid.UUID, edges []Edge) error {
	_, fromMemory := next.memories[from]
	if _, fromProject := next.projects[from]; !fromMemory && !fromProject {
		return errors.New("no such memory or project")
	}
	type key struct {
		to uuid.UUID
		t  EdgeType
	}
	seen := ds.NewSet[key]()
	for i, e := range edges {
		if e.From != from {
			return fmt.Errorf("[%d]: from is %s", i, e.From)
		}
		if e.To == uuid.Nil {
			return fmt.Errorf("[%d]: missing to", i)
		}
		switch e.Type {
		case EdgeEvidencedBy:
			if !fromMemory {
				return fmt.Errorf("[%d]: evidenced_by must start at a memory", i)
			}
			if _, ok := next.activeExperiences[e.To]; !ok {
				return fmt.Errorf("[%d]: experience %s not found", i, e.To)
			}
		case EdgeGeneralizes, EdgeRelated:
			if !fromMemory {
				return fmt.Errorf("[%d]: %s must start at a memory", i, e.Type)
			}
			if e.To == from {
				return fmt.Errorf("[%d]: links to itself", i)
			}
		case EdgeBriefSource:
			if fromMemory {
				return fmt.Errorf("[%d]: brief_source must start at a project", i)
			}
		default:
			return fmt.Errorf("[%d]: unknown type %q", i, e.Type)
		}
		k := key{e.To, e.Type}
		if seen.Exists(k) {
			return fmt.Errorf("[%d]: duplicate %s link to %s", i, e.Type, e.To)
		}
		seen.Add(k)
	}
	return nil
}

func (s *MemoryStore) stage(dir string, jobID uuid.UUID, ops []fileOp) (*commitJournal, error) {
	stageRel := filepath.Join(dir, "stage")
	if err := os.Mkdir(s.path(stageRel), 0o700); err != nil {
		return nil, err
	}
	j := &commitJournal{JobID: jobID}
	backedUp := ds.NewSet[string]()
	backup := func(rel string) error {
		if backedUp.Exists(rel) {
			return nil
		}
		backedUp.Add(rel)
		data, err := os.ReadFile(s.path(rel))
		if errors.Is(err, os.ErrNotExist) {
			j.Backups = append(j.Backups, fileBackup{Path: rel})
			return nil
		}
		if err != nil {
			return err
		}
		copyRel := filepath.Join(stageRel, fmt.Sprintf("backup-%d", len(j.Backups)))
		if err := writeSynced(s.path(copyRel), data); err != nil {
			return err
		}
		j.Backups = append(j.Backups, fileBackup{Path: rel, Existed: true, Copy: copyRel})
		return nil
	}

	for i, op := range ops {
		var err error
		switch op.Kind {
		case opWrite:
			op.Staged = filepath.Join(stageRel, fmt.Sprintf("new-%d", i))
			if err = writeSynced(s.path(op.Staged), op.data); err == nil {
				err = backup(op.Path)
			}
		case opDelete:
			err = backup(op.Path)
		case opMove:
			if err = backup(op.MoveFrom); err == nil {
				err = backup(op.Path)
			}
		}
		if err != nil {
			return nil, err
		}
		j.Ops = append(j.Ops, op)
	}

	data, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}
	tmp := s.path(filepath.Join(dir, journalFileName+".tmp"))
	if err := writeSynced(tmp, data); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, s.path(filepath.Join(dir, journalFileName))); err != nil {
		return nil, err
	}
	return j, syncDir(s.path(dir))
}

func (s *MemoryStore) unstage(dir string) {
	_ = os.Remove(s.path(filepath.Join(dir, journalFileName)))
	_ = os.Remove(s.path(filepath.Join(dir, journalFileName+".tmp")))
	_ = os.RemoveAll(s.path(filepath.Join(dir, "stage")))
}

func (s *MemoryStore) apply(j *commitJournal) error {
	dirs := ds.NewSet[string]()
	for _, op := range j.Ops {
		target := s.path(op.Path)
		var err error
		switch op.Kind {
		case opWrite:
			if err = EnsureDir(filepath.Dir(target)); err == nil {
				err = os.Rename(s.path(op.Staged), target)
			}
		case opDelete:
			if err = os.Remove(target); errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		case opMove:
			if err = EnsureDir(filepath.Dir(target)); err == nil {
				err = os.Rename(s.path(op.MoveFrom), target)
			}
			dirs.Add(filepath.Dir(s.path(op.MoveFrom)))
		}
		if err != nil {
			return fmt.Errorf("%s %s: %w", op.Kind, op.Path, err)
		}
		dirs.Add(filepath.Dir(target))
	}
	for _, dir := range dirs.ToSlice() {
		if err := syncDir(dir); err != nil {
			return err
		}
	}
	return os.Remove(s.path(filepath.Join(jobRel(j.JobID), journalFileName)))
}

// rollback is idempotent: a crash halfway through is finished at startup.
func (s *MemoryStore) rollback(j *commitJournal) error {
	var errs []error
	for _, b := range j.Backups {
		path := s.path(b.Path)
		if !b.Existed {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		data, err := os.ReadFile(s.path(b.Copy))
		if err == nil {
			if err = EnsureDir(filepath.Dir(path)); err == nil {
				err = atomicWrite(path, data, 0o600)
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("restore %s: %w", b.Path, err))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	err := os.Remove(s.path(filepath.Join(jobRel(j.JobID), journalFileName)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// readJournal returns nil, nil when the job has no commit.json.
func (s *MemoryStore) readJournal(dir string) (*commitJournal, error) {
	data, err := os.ReadFile(s.path(filepath.Join(dir, journalFileName)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("memory store: read journal %s: %w", dir, err)
	}
	var j commitJournal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("memory store: parse journal %s: %w", dir, err)
	}
	return &j, nil
}
