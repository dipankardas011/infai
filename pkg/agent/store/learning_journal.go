package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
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
	Timestamp   time.Time              `json:"ts"`
	Outcome     LearningOutcome        `json:"outcome"`
	Mode        contracts.LearningMode `json:"mode,omitempty"`
	SessionID   uuid.UUID              `json:"session_id"`
	Corrections int                    `json:"corrections"`
	Observed    string                 `json:"observed,omitempty"` // Observed by Agent
	Reason      string                 `json:"reason,omitempty"`   // Feedback by the user
}

func learningJournalFile(projectID uuid.UUID) string {
	return filepath.Join(learningJournalDir, projectID.String()+".jsonl")
}

func (s *MemoryStore) LearningJournalEntries(projectID uuid.UUID) ([]LearningEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rel := learningJournalFile(projectID)
	data, err := os.ReadFile(s.path(rel))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("memory store: %s: %w", rel, err)
	}

	var entries []LearningEntry
	for line := range bytes.Lines(data) {
		var entry LearningEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			return nil, fmt.Errorf("memory store: %s line %d: %w", rel, len(entries)+1, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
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
