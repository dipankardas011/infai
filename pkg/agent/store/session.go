package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

// SessionMeta is the runtime session metadata.
type SessionMeta struct {
	ID         uuid.UUID   `json:"id"`
	ParentID   uuid.UUID   `json:"parent_id"` // uuid.Nil Default value is this only
	Offsprings []uuid.UUID `json:"offsprings,omitempty"`
	Name       string      `json:"name,omitempty"`
	Provider   string      `json:"provider"`
	Model      string      `json:"model"`
	Cwd        string      `json:"cwd,omitempty"`
	ProjectID  uuid.UUID   `json:"project_id,omitzero"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`

	AgentKind    contracts.AgentKind    `json:"agent_kind"`
	LearningMode contracts.LearningMode `json:"learning_mode,omitempty"`

	EvalBashScript *string `json:"eval_bash_script"`
	MaxTurns       *uint64 `json:"max_turns,omitempty"`

	// Conclusion records how the session ended, written once when it does and
	// never rewritten. Nil while the session has not ended.
	Conclusion *SessionConclusion `json:"conclusion,omitempty"`

	LastTurnMeta *LastTurnMeta `json:"last_turn_meta,omitempty"`

	// ClaudeCLIMeta is the Claude Code CLI conversation resume state. Nil for
	// sessions that do not use the claude-cli provider.
	ClaudeCLIMeta *contracts.ClaudeCLIMeta `json:"claude_cli_meta,omitempty"`
}

type SessionConclusion struct {
	// Status is the settled status the session ended on.
	Status contracts.SessionStatus `json:"status"`
	Reason string                  `json:"reason,omitempty"`
}

type LastTurnMeta struct {
	Usage         contracts.TokenUsage `json:"usage"`
	ContextWindow uint64               `json:"context_window"`

	// The model that produced this report, which is not always the session's
	// current model: a session can switch models, and these numbers were
	// measured against the window of the one that answered.
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

type sessionFile struct {
	ID             uuid.UUID                `json:"id"`
	ParentID       uuid.UUID                `json:"parent_id"`
	Offsprings     []uuid.UUID              `json:"offsprings,omitempty"`
	Name           string                   `json:"name,omitempty"`
	Cwd            string                   `json:"cwd,omitempty"`
	ProjectID      uuid.UUID                `json:"project_id,omitzero"`
	CurrentModel   currentModel             `json:"current_model"`
	CreatedAt      time.Time                `json:"created_at"`
	UpdatedAt      time.Time                `json:"updated_at"`
	Conclusion     *SessionConclusion       `json:"conclusion,omitempty"`
	LastTurnMeta   *LastTurnMeta            `json:"last_turn_meta,omitempty"`
	AgentKind      contracts.AgentKind      `json:"agent_kind"`
	LearningMode   contracts.LearningMode   `json:"learning_mode,omitempty"`
	EvalBashScript *string                  `json:"eval_bash_script"`
	MaxTurns       *uint64                  `json:"max_turns,omitempty"`
	ClaudeCLIMeta  *contracts.ClaudeCLIMeta `json:"claude_cli_meta,omitempty"`
}

// this helps when we resume we can use this to get the client connection up.
type currentModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func newSessionFile(meta SessionMeta) sessionFile {
	file := sessionFile{
		ID:         meta.ID,
		ParentID:   meta.ParentID,
		Offsprings: append([]uuid.UUID(nil), meta.Offsprings...),
		Name:       meta.Name,
		Cwd:        meta.Cwd,
		ProjectID:  meta.ProjectID,
		CurrentModel: currentModel{
			Provider: meta.Provider,
			Model:    meta.Model,
		},
		CreatedAt:      meta.CreatedAt,
		UpdatedAt:      meta.UpdatedAt,
		AgentKind:      meta.AgentKind,
		LearningMode:   meta.LearningMode,
		EvalBashScript: meta.EvalBashScript,
		MaxTurns:       meta.MaxTurns,
	}
	if meta.Conclusion != nil {
		conclusion := *meta.Conclusion
		file.Conclusion = &conclusion
	}
	if meta.LastTurnMeta != nil {
		lastTurn := *meta.LastTurnMeta
		file.LastTurnMeta = &lastTurn
	}
	if meta.ClaudeCLIMeta != nil {
		cli := *meta.ClaudeCLIMeta
		file.ClaudeCLIMeta = &cli
	}
	return file
}

func (f sessionFile) meta() SessionMeta {
	// Sessions written before the agent kind was recorded carry no value here.
	// They were all interactive by construction, and an empty kind matches no
	// branch of the agent loop, so it must never reach a resumed session.
	agentKind := f.AgentKind
	if agentKind == "" {
		agentKind = contracts.InteractiveAgent
	}

	meta := SessionMeta{
		ID:             f.ID,
		ParentID:       f.ParentID,
		Offsprings:     append([]uuid.UUID(nil), f.Offsprings...),
		Name:           f.Name,
		Provider:       f.CurrentModel.Provider,
		Model:          f.CurrentModel.Model,
		Cwd:            f.Cwd,
		ProjectID:      f.ProjectID,
		CreatedAt:      f.CreatedAt,
		UpdatedAt:      f.UpdatedAt,
		AgentKind:      agentKind,
		LearningMode:   f.LearningMode,
		EvalBashScript: f.EvalBashScript,
		MaxTurns:       f.MaxTurns,
	}
	if f.Conclusion != nil {
		conclusion := *f.Conclusion
		meta.Conclusion = &conclusion
	}
	if f.LastTurnMeta != nil {
		lastTurn := *f.LastTurnMeta
		meta.LastTurnMeta = &lastTurn
	}
	if f.ClaudeCLIMeta != nil {
		cli := *f.ClaudeCLIMeta
		meta.ClaudeCLIMeta = &cli
	}
	return meta
}

// RecordKind identifies the durable event type written to a session timeline.
type RecordKind string

const (
	KindMessage             RecordKind = "message"
	KindDelta               RecordKind = "delta"
	KindCompaction          RecordKind = "compaction"
	KindSidecarLoopResponse RecordKind = "sidecar_loop"
)

// CompactionRecord marks a point where the active model context was replaced
// by a continuation summary. Earlier timeline events remain untouched.
type CompactionRecord struct {
	Summary       string                        `json:"summary"`
	TaskChecklist *contracts.TaskChecklistState `json:"task_checklist,omitempty"`
}

// Record is one durable event in a session timeline. Deltas are live-only and
// fan out to sinks; everything else is durable. Tool calls and their results
// are not separate records: they live inside the assistant message's ToolCalls
// and the following "tool" role message.
type Record struct {
	Kind       RecordKind             `json:"kind"`
	Timestamp  time.Time              `json:"ts"`
	Message    *contracts.ChatMessage `json:"message,omitempty"`
	Text       string                 `json:"text,omitempty"`
	Compaction *CompactionRecord      `json:"compaction,omitempty"`
}

// SessionStore reads and writes session timelines under harness/sessions,
// one <uuid> directory per session.
type SessionStore struct {
	root string
	mu   sync.Mutex
}

func OpenSessionStore() (*SessionStore, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	return NewSessionStore(root + "/sessions")
}

// NewSessionStore creates a session store rooted at an explicit directory.
// Used by the harness and by tests that want a sandboxed location.
func NewSessionStore(root string) (*SessionStore, error) {
	if err := EnsureDir(root); err != nil {
		return nil, err
	}
	return &SessionStore{root: root}, nil
}

// SessionStoreDirectory returns the durable event timeline directory for a session.
func (s *SessionStore) SessionStoreDirectory(id uuid.UUID) string {
	return filepath.Join(s.root, id.String())
}

func (s *SessionStore) sessionMetaPath(id uuid.UUID) string {
	return filepath.Join(s.SessionStoreDirectory(id), "session.json")
}

// SaveMeta writes the small session index file used for fast session listing.
func (s *SessionStore) SaveMeta(meta SessionMeta) error {
	if meta.ID == uuid.Nil {
		return fmt.Errorf("store: session metadata has no id")
	}
	if err := EnsureDir(s.SessionStoreDirectory(meta.ID)); err != nil {
		return err
	}
	data, err := json.MarshalIndent(newSessionFile(meta), "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode session metadata: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tmp, err := os.CreateTemp(s.SessionStoreDirectory(meta.ID), "session.json.*.tmp")
	if err != nil {
		return fmt.Errorf("store: stage session metadata: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("store: write session metadata: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close session metadata: %w", err)
	}
	if err := os.Rename(tmpPath, s.sessionMetaPath(meta.ID)); err != nil {
		return fmt.Errorf("store: commit session metadata: %w", err)
	}
	return nil
}

// LoadMeta reads the lightweight session metadata without opening its
// timeline.
func (s *SessionStore) LoadMeta(id uuid.UUID) (SessionMeta, error) {
	data, err := os.ReadFile(s.sessionMetaPath(id))
	if err != nil {
		return SessionMeta{}, fmt.Errorf("store: read session metadata: %w", err)
	}
	var file sessionFile
	if err := json.Unmarshal(data, &file); err != nil {
		return SessionMeta{}, fmt.Errorf("store: decode session metadata: %w", err)
	}
	if file.ID == uuid.Nil {
		return SessionMeta{}, fmt.Errorf("store: session metadata has no id")
	}
	return file.meta(), nil
}

// LoadSessionTimelineClient opens the authoritative event history for a session.
func (s *SessionStore) LoadSessionTimelineClient(id uuid.UUID) (*Timeline, error) {
	return NewTimeline(s.SessionStoreDirectory(id), TimelineOptions{})
}

// List returns every session's lightweight metadata, newest-updated first.
func (s *SessionStore) List() ([]SessionMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, fmt.Errorf("store: read timeline sessions: %w", err)
	}
	metas := make([]SessionMeta, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		_, err := uuid.Parse(entry.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.root, entry.Name(), "session.json"))
		if err != nil {
			continue
		}
		var file sessionFile
		if err := json.Unmarshal(data, &file); err != nil || file.ID == uuid.Nil {
			continue
		}
		metas = append(metas, file.meta())
	}
	sort.Slice(metas, func(i, j int) bool {
		return metas[i].UpdatedAt.After(metas[j].UpdatedAt)
	})
	return metas, nil
}

// Delete removes a session timeline from disk. Missing directories are not an
// error.
func (s *SessionStore) Delete(id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.RemoveAll(s.SessionStoreDirectory(id)); err != nil {
		return fmt.Errorf("store: delete timeline: %w", err)
	}
	return nil
}
