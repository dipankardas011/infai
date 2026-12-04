package patches

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

// m0001 gives every session saved before projects existed a project, named
// after the folder it ran in. A sidecar joins its parent's project.
func m0001(env Env) error {
	sessions, err := env.Sessions.List()
	if err != nil {
		return err
	}

	byID := make(map[uuid.UUID]store.SessionMeta, len(sessions))
	for _, s := range sessions {
		byID[s.ID] = s
	}
	byName := make(map[string]uuid.UUID)
	for _, p := range env.Projects.Projects() {
		byName[strings.ToLower(p.Name)] = p.ID
	}

	for _, s := range sessions {
		if s.ProjectID != uuid.Nil {
			continue
		}
		id, err := projectOf(origin(s, byID), byName, env.Projects)
		if err != nil {
			return err
		}
		s.ProjectID = id
		if err := env.Sessions.SaveMeta(s); err != nil {
			return fmt.Errorf("session %s: %w", s.ID, err)
		}
	}
	return nil
}

// origin is the session whose project s should share: its nearest ancestor
// that already has one, or the top of its parent chain. It takes at most one
// step per session, so a corrupt parent cycle still ends.
func origin(s store.SessionMeta, byID map[uuid.UUID]store.SessionMeta) store.SessionMeta {
	for range len(byID) {
		parent, ok := byID[s.ParentID]
		if s.ProjectID != uuid.Nil || !ok {
			break
		}
		s = parent
	}
	return s
}

// projectOf returns s's project, or the one named after the folder s ran in,
// creating it the first time that name comes up.
func projectOf(s store.SessionMeta, byName map[string]uuid.UUID, projects *store.ProjectRegistry) (uuid.UUID, error) {
	if s.ProjectID != uuid.Nil {
		return s.ProjectID, nil
	}
	name := defaultProjectName(s.Cwd)
	if id, ok := byName[strings.ToLower(name)]; ok {
		return id, nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	if err := projects.Create(id, name); err != nil {
		return uuid.Nil, err
	}
	byName[strings.ToLower(name)] = id
	return id, nil
}

func defaultProjectName(cwd string) string {
	switch name := filepath.Base(filepath.Clean(cwd)); name {
	case "/":
		return "root"
	case ".":
		return "Unnamed project"
	default:
		return name
	}
}
