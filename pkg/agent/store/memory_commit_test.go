package store

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMemoryStoreApplyRollsBackFailedWrite(t *testing.T) {
	tests := []struct {
		name        string
		readOnlyDir string
		wantErrPath string
	}{
		{name: "journal", readOnlyDir: ".", wantErrPath: journalFileName},
		{name: "first write", readOnlyDir: experiencesDir, wantErrPath: experiencesDir},
		{name: "second write", readOnlyDir: memoriesDir, wantErrPath: memoriesDir},
		{name: "last write", readOnlyDir: projectBriefDir, wantErrPath: projectBriefDir},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "memory")
			memoryStore, change := newSeededMemoryStore(t, root)
			before := readFiles(t, root)
			restore := makeReadOnly(t, filepath.Join(root, tt.readOnlyDir))

			err := memoryStore.Apply(change)
			if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), tt.wantErrPath) {
				t.Fatalf("Apply() error = %v, want a permission error on %s", err, tt.wantErrPath)
			}
			requireFiles(t, root, before)
			if _, ok := memoryStore.GetMemory(change.Add[0].ID); ok {
				t.Fatal("GetMemory() returns a memory whose commit failed")
			}

			restore()
			requireApplies(t, memoryStore, change)
		})
	}
}

func TestOpenMemoryStoreRollsBackInterruptedCommit(t *testing.T) {
	memoryStore, change := newSeededMemoryStore(t, t.TempDir())
	total := len(planChange(t, memoryStore, change))

	for writes := range total + 1 {
		t.Run(fmt.Sprintf("after %d of %d writes", writes, total), func(t *testing.T) {
			root := t.TempDir()
			memoryStore, change := newSeededMemoryStore(t, root)
			before := readFiles(t, root)
			interruptCommit(t, memoryStore, change, writes)

			reopened := openMemoryStore(t, root)
			requireFiles(t, root, before)
			requireApplies(t, reopened, change)
		})
	}
}

func TestMemoryStoreRefusesWritesAfterFailedRollback(t *testing.T) {
	root := t.TempDir()
	memoryStore, change := newSeededMemoryStore(t, root)
	before := readFiles(t, root)
	entries := interruptCommit(t, memoryStore, change, 1)
	restore := makeReadOnly(t, filepath.Join(root, experiencesDir))

	errCommit := errors.New("disk full")
	err := memoryStore.abortCommit(entries[:1], errCommit)
	if !errors.Is(err, errCommit) || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("abortCommit() error = %v, want the commit and the rollback error", err)
	}
	restore()

	if err := memoryStore.Apply(change); !errors.Is(err, errCommit) {
		t.Fatalf("Apply() error = %v, want it refused because of %v", err, errCommit)
	}
	if _, err := memoryStore.RetrieveMemory(change.Update[0].ID); err != nil {
		t.Fatalf("RetrieveMemory() error = %v, want reads to work", err)
	}

	reopened := openMemoryStore(t, root)
	requireFiles(t, root, before)
	requireApplies(t, reopened, change)
}

func TestOpenMemoryStoreRefusesDamagedJournal(t *testing.T) {
	tests := []struct {
		name    string
		journal string
	}{
		{name: "empty", journal: ``},
		{name: "cut short", journal: `{"entries":[{"path":"edges.jsonl","existed":false}`},
		{name: "relative path outside the store", journal: `{"entries":[{"path":"../outside.json","existed":false},{"path":"edges.jsonl","existed":false}]}`},
		{name: "absolute path", journal: `{"entries":[{"path":"/outside.json","existed":false},{"path":"edges.jsonl","existed":false}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "memory")
			newSeededMemoryStore(t, root)
			writeFile(t, filepath.Join(parent, "outside.json"), "outside")
			writeFile(t, filepath.Join(root, journalFileName), tt.journal)
			before := readFiles(t, parent)

			if _, err := OpenMemoryStore(root); err == nil {
				t.Fatal("OpenMemoryStore() error = nil, want the journal refused")
			}
			requireFiles(t, parent, before)
		})
	}
}

func newSeededMemoryStore(t *testing.T, root string) (*MemoryStore, Change) {
	t.Helper()
	projectID := uuid.New()
	kept, keptExperience := newTestMemory("kept"), newTestExperience("kept")
	deleted, deletedExperience := newTestMemory("deleted"), newTestExperience("deleted")
	added, addedExperience := newTestMemory("added"), newTestExperience("added")

	seeds := []Change{
		{
			Experience: &keptExperience,
			Add:        []Memory{kept},
			ReplaceLinks: map[uuid.UUID]LinkSet{
				kept.ID:   {keptExperience.ID: EdgeEvidencedBy},
				projectID: {kept.ID: EdgeBriefSource},
			},
			ProjectBriefs: []ProjectBrief{{ProjectBriefMeta: ProjectBriefMeta{ProjectID: projectID}, TLDR: "first"}},
		},
		{
			Experience:   &deletedExperience,
			Add:          []Memory{deleted},
			ReplaceLinks: map[uuid.UUID]LinkSet{deleted.ID: {deletedExperience.ID: EdgeEvidencedBy}},
		},
	}
	memoryStore := openMemoryStore(t, root)
	for _, seed := range seeds {
		if err := memoryStore.Apply(seed); err != nil {
			t.Fatal(err)
		}
	}

	if err := memoryStore.RecordUsage(MemoryOpened, deleted.ID); err != nil {
		t.Fatal(err)
	}

	updated := kept
	updated.Body = "updated"
	return memoryStore, Change{
		Experience:     &addedExperience,
		Add:            []Memory{added},
		Update:         []Memory{updated},
		DeleteMemories: []uuid.UUID{deleted.ID},
		ReplaceLinks:   map[uuid.UUID]LinkSet{added.ID: {addedExperience.ID: EdgeEvidencedBy}},
		ProjectBriefs:  []ProjectBrief{{ProjectBriefMeta: ProjectBriefMeta{ProjectID: projectID}, TLDR: "second"}},
	}
}

func newTestMemory(name string) Memory {
	return Memory{
		MemoryMeta: MemoryMeta{
			ID:          uuid.New(),
			Title:       name,
			Description: name,
			Condition:   name,
			Triggers:    []string{"one", "two", "three"},
		},
		Body: name,
	}
}

func newTestExperience(name string) Experience {
	return Experience{
		ExperienceMeta: ExperienceMeta{ID: uuid.New(), Summary: name, Keywords: []string{name}},
		WhatHappened:   name,
		WhyItMatters:   name,
	}
}

func openMemoryStore(t *testing.T, root string) *MemoryStore {
	t.Helper()
	memoryStore, err := OpenMemoryStore(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(memoryStore.Close)
	return memoryStore
}

func planChange(t *testing.T, memoryStore *MemoryStore, change Change) []fileOp {
	t.Helper()
	plan, err := memoryStore.planWrites(change, memoryStore.state.withChange(change))
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// interruptCommit leaves the folder as a crash would: the journal is written, but only the first writes of the plan are done.
func interruptCommit(t *testing.T, memoryStore *MemoryStore, change Change, writes int) []journalEntry {
	t.Helper()
	plan := planChange(t, memoryStore, change)
	entries, err := memoryStore.beforeImages(plan)
	if err != nil {
		t.Fatal(err)
	}
	data, err := marshalJSON(journal{Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, memoryStore.path(journalFileName), string(data))

	for _, op := range plan[:writes] {
		if op.Delete {
			if err := os.Remove(memoryStore.path(op.Path)); err != nil {
				t.Fatal(err)
			}
			continue
		}
		writeFile(t, memoryStore.path(op.Path), string(op.Data))
	}
	return entries
}

func requireApplies(t *testing.T, memoryStore *MemoryStore, change Change) {
	t.Helper()
	if err := memoryStore.Apply(change); err != nil {
		t.Fatalf("Apply() error = %v, want the store usable again", err)
	}

	reopened := openMemoryStore(t, memoryStore.root)
	for _, want := range []Memory{change.Add[0], change.Update[0]} {
		got, err := reopened.RetrieveMemory(want.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Body != want.Body {
			t.Fatalf("memory %q body = %q, want %q", want.Title, got.Body, want.Body)
		}
	}
	if _, ok := reopened.GetMemory(change.DeleteMemories[0]); ok {
		t.Fatal("GetMemory() returns a deleted memory")
	}
}

func readFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func requireFiles(t *testing.T, root string, want map[string]string) {
	t.Helper()
	if got := readFiles(t, root); !maps.Equal(got, want) {
		t.Fatalf("files changed\n got: %v\nwant: %v", got, want)
	}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func makeReadOnly(t *testing.T, dir string) (restore func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	restore = func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Error(err)
		}
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restore)
	return restore
}
