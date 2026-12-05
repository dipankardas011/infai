package patches

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

func m0001(root string) error {
	sessions, err := m0001ReadSessions(filepath.Join(root, "sessions"))
	if err != nil {
		return err
	}
	byID := make(map[string]*m0001Session, len(sessions))
	for _, s := range sessions {
		byID[s.id] = s
	}

	projects, err := m0001ReadProjects(filepath.Join(root, "projects.json"))
	if err != nil {
		return err
	}

	for _, s := range sessions {
		if s.projectID != "" {
			continue
		}
		id, err := projects.id(m0001ProjectName(s.origin(byID).cwd))
		if err != nil {
			return err
		}
		if err := s.setProject(id); err != nil {
			return fmt.Errorf("session %s: %w", s.id, err)
		}
	}
	return nil
}

// m0001Session is one session.json as it was before projects, plus the keys
// this patch must leave alone.
type m0001Session struct {
	path      string
	raw       map[string]json.RawMessage
	id        string
	parentID  string
	cwd       string
	projectID string
}

func m0001ReadSessions(dir string) ([]*m0001Session, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var sessions []*m0001Session
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name(), "session.json")
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}

		s := &m0001Session{path: path, raw: map[string]json.RawMessage{}}
		if err := json.Unmarshal(data, &s.raw); err != nil {
			continue // not a session the harness wrote
		}
		s.id = m0001String(s.raw["id"])
		if s.id == "" {
			continue
		}
		s.parentID = m0001String(s.raw["parent_id"])
		s.cwd = m0001String(s.raw["cwd"])
		if project := m0001String(s.raw["project_id"]); project != uuid.Nil.String() {
			s.projectID = project
		}
		sessions = append(sessions, s)
	}
	return sessions, nil
}

// origin is the session whose project s should share: its nearest ancestor
// that already has one, or the top of its parent chain. It takes at most one
// step per session, so a corrupt parent cycle still ends.
func (s *m0001Session) origin(byID map[string]*m0001Session) *m0001Session {
	for range len(byID) {
		parent, ok := byID[s.parentID]
		if s.projectID != "" || !ok {
			break
		}
		s = parent
	}
	return s
}

func (s *m0001Session) setProject(id string) error {
	s.raw["project_id"] = json.RawMessage(strconv.Quote(id))
	data, err := json.MarshalIndent(s.raw, "", "  ")
	if err != nil {
		return err
	}
	return m0001WriteFile(s.path, data)
}

// m0001Projects is projects.json, {"<uuid>": "<name>"}.
type m0001Projects struct {
	path   string
	raw    map[string]string
	byName map[string]string // lowercased name -> id
}

func m0001ReadProjects(path string) (*m0001Projects, error) {
	p := &m0001Projects{path: path, raw: map[string]string{}, byName: map[string]string{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &p.raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for id, name := range p.raw {
		p.byName[strings.ToLower(name)] = id
	}
	return p, nil
}

// id returns the project called name, registering it on first use so a crash
// halfway through the migration never strands a session on an unknown project.
func (p *m0001Projects) id(name string) (string, error) {
	if id, ok := p.byName[strings.ToLower(name)]; ok {
		return id, nil
	}
	v7, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	id := v7.String()
	p.raw[id] = name
	p.byName[strings.ToLower(name)] = id

	data, err := json.Marshal(p.raw)
	if err != nil {
		return "", err
	}
	return id, m0001WriteFile(p.path, data)
}

func m0001ProjectName(cwd string) string {
	switch name := filepath.Base(filepath.Clean(cwd)); name {
	case "/":
		return "root"
	case ".":
		return "Unnamed project"
	default:
		return name
	}
}

func m0001String(raw json.RawMessage) (s string) {
	_ = json.Unmarshal(raw, &s) // a missing or non-string field reads as ""
	return s
}

// m0001WriteFile replaces path in one rename, so a crash leaves either the old
// file or the new one.
func m0001WriteFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
