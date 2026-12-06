package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

const MaxPersona = 2000

const personaFileName = "PERSONA.md"

// Persona is what the user wrote about themselves, "" until they write it.
// Only the user writes it; agents never do. §.agents/design/memory.md 1
func (s *MemoryStore) Persona() (string, error) {
	data, err := os.ReadFile(s.path(personaFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("memory store: %s: %w", personaFileName, err)
	}
	text := strings.TrimSpace(string(data))
	if err := checkText(personaFileName, text, MaxPersona, false); err != nil {
		return "", err
	}
	return text, nil
}

func (s *MemoryStore) SetPersona(text string) error {
	text = strings.TrimSpace(text)
	if err := checkText("persona", text, MaxPersona, true); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writable(); err != nil {
		return err
	}
	return AtomicWrite(s.path(personaFileName), []byte(text), 0o600)
}
