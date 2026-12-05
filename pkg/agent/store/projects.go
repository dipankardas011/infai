package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
)

const projectsFileName = "projects.json"

// ErrProjectNotFound: only Rename needs an existing project.
var ErrProjectNotFound = errors.New("store: project not found")

// ErrProjectExists: Create never overwrites a registered id.
var ErrProjectExists = errors.New("store: project already exists")

type Project struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ProjectRegistry is projects.json, {"<uuid>": "name"}: the only place project
// names live. The memory folder knows a project only by its proj_<uuid> folder.
type ProjectRegistry struct {
	path  string
	mu    sync.RWMutex
	names map[uuid.UUID]string
}

func OpenProjectRegistry(root string) (*ProjectRegistry, error) {
	r := &ProjectRegistry{path: filepath.Join(root, projectsFileName)}
	data, err := os.ReadFile(r.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("store: read %s: %w", projectsFileName, err)
	default:
		if err := json.Unmarshal(data, &r.names); err != nil {
			return nil, fmt.Errorf("store: invalid %s: %w", projectsFileName, err)
		}
	}
	if r.names == nil {
		r.names = map[uuid.UUID]string{}
	}
	return r, nil
}

func (r *ProjectRegistry) Exists(id uuid.UUID) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.names[id]
	return ok
}

func (r *ProjectRegistry) Name(id uuid.UUID) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.names[id]
}

// Projects is unordered.
func (r *ProjectRegistry) Projects() []Project {
	r.mu.RLock()
	defer r.mu.RUnlock()
	projects := make([]Project, 0, len(r.names))
	for id, name := range r.names {
		projects = append(projects, Project{ID: id, Name: name})
	}
	return projects
}

func (r *ProjectRegistry) Create(id uuid.UUID, name string) error {
	name = strings.TrimSpace(name)
	if id == uuid.Nil || name == "" {
		return errors.New("store: a project needs an id and a name")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.names[id]; ok {
		return fmt.Errorf("%w: %s", ErrProjectExists, id)
	}
	next := maps.Clone(r.names)
	next[id] = name
	return r.store(next)
}

func (r *ProjectRegistry) Rename(id uuid.UUID, name string) error {
	name = strings.TrimSpace(name)
	if id == uuid.Nil || name == "" {
		return errors.New("store: a project needs an id and a name")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.names[id]; !ok {
		return fmt.Errorf("%w: %s", ErrProjectNotFound, id)
	}
	next := maps.Clone(r.names)
	next[id] = name
	return r.store(next)
}

func (r *ProjectRegistry) Delete(id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.names[id]; !ok {
		return nil
	}
	next := maps.Clone(r.names)
	delete(next, id)
	return r.store(next)
}

func (r *ProjectRegistry) store(next map[uuid.UUID]string) error {
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := EnsureDir(filepath.Dir(r.path)); err != nil {
		return err
	}
	if err := AtomicWrite(r.path, data, 0o600); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	r.names = next
	return nil
}
