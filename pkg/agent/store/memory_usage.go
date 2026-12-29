package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

type UsageEvent string

const (
	MemoryInjected UsageEvent = "injected"
	MemoryRecalled UsageEvent = "recalled"
	MemoryOpened   UsageEvent = "opened"
)

type UsageCounter struct {
	Count int       `json:"count"`
	Last  time.Time `json:"last"`
}

type MemoryUsage struct {
	Injected UsageCounter `json:"injected,omitzero"` // attached to a human message by the harness
	Recalled UsageCounter `json:"recalled,omitzero"` // returned by recall_memories
	Opened   UsageCounter `json:"opened,omitzero"`   // read in full with inspect_memory
}

func (u *MemoryUsage) add(event UsageEvent, at time.Time) error {
	var counter *UsageCounter
	switch event {
	case MemoryInjected:
		counter = &u.Injected
	case MemoryRecalled:
		counter = &u.Recalled
	case MemoryOpened:
		counter = &u.Opened
	default:
		return fmt.Errorf("unknown usage event %q", event)
	}
	counter.Count++
	counter.Last = at
	return nil
}

func memoryUsageFile(id uuid.UUID) string {
	return filepath.Join(memoriesDir, id.String()+".stat")
}

// RecordUsage skips memories that are no longer stored, so a late count cannot bring back the file of a deleted one.
func (s *MemoryStore) RecordUsage(event UsageEvent, ids ...uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}

	now := time.Now().UTC()
	var errs []error
	for _, id := range ids {
		if _, ok := s.state.memories[id]; !ok {
			continue
		}
		if err := s.recordUsage(id, event, now); err != nil {
			errs = append(errs, fmt.Errorf("memory store: %s: %w", memoryUsageFile(id), err))
		}
	}
	return errors.Join(errs...)
}

func (s *MemoryStore) recordUsage(id uuid.UUID, event UsageEvent, at time.Time) error {
	path := s.path(memoryUsageFile(id))
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	var usage MemoryUsage
	var damaged error
	if err == nil {
		if usage, damaged = decodeJSON[MemoryUsage](data); damaged != nil {
			usage = MemoryUsage{}
			damaged = fmt.Errorf("counts start again: %w", damaged)
		}
	}

	if err := usage.add(event, at); err != nil {
		return err
	}
	if data, err = marshalJSON(usage); err != nil {
		return err
	}
	return errors.Join(damaged, AtomicWrite(path, data, 0o600))
}
