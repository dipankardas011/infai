package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

const (
	learningJournalDir      = "objects/learning_journal"
	learningJournalMaxLines = 100
)

type LearningOutcome string

const (
	LearningSaved    LearningOutcome = "saved"
	LearningDeclined LearningOutcome = "declined"
)

type LearningEntry struct {
	Timestamp   time.Time       `json:"ts"`
	Outcome     LearningOutcome `json:"outcome"`
	SessionID   uuid.UUID       `json:"session_id"`
	Corrections int             `json:"corrections"`
	Observed    string          `json:"observed,omitempty"` // Observed by Agent
	Reason      string          `json:"reason,omitempty"`   // Feedback by the user
}

func learningJournalFile(projectID uuid.UUID) string {
	return filepath.Join(learningJournalDir, projectID.String()+".jsonl")
}

func (s *MemoryStore) AppendLearning(projectID uuid.UUID, entry LearningEntry) error {
	line, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode learning entry: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}

	rel := learningJournalFile(projectID)
	data, err := os.ReadFile(s.path(rel))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("memory store: %s: %w", rel, err)
	}

	var lines [][]byte
	if data = bytes.TrimSpace(data); len(data) > 0 {
		lines = bytes.Split(data, []byte("\n"))
	}

	lines = append(lines, line)
	if extra := len(lines) - learningJournalMaxLines; extra > 0 {
		lines = lines[extra:]
	}

	return AtomicWrite(s.path(rel), append(bytes.Join(lines, []byte("\n")), '\n'), 0o600)
}
