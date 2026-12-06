package engine

import (
	"fmt"
	"strings"
	"unicode/utf8"

	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/prompts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

// memoryContext is what a session's system prompt starts with. A persona that
// cannot be read is left out rather than blocking the session.
func (e *InfaiAgentEngine) memoryContext(projectID uuid.UUID) prompts.MemoryContext {
	var mc prompts.MemoryContext
	if persona, err := e.memoryStore.Persona(); err != nil {
		e.bgLogger.Warn("persona left out of the system prompt", "error", err)
	} else {
		mc.Persona = persona
	}
	e.memoryStore.View(func(st *store.MemoryState) {
		if b, ok := st.Brief(projectID); ok {
			mc.Brief, mc.BriefRevision = b.Text, b.Revision
		}
	})
	return mc
}

func (e *InfaiAgentEngine) Persona() (string, error) {
	return e.memoryStore.Persona()
}

// SetPersona saves what the user wrote; sessions read it when they start.
func (e *InfaiAgentEngine) SetPersona(text string) error {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > store.MaxPersona {
		return fmt.Errorf("%w: persona must be 1-%d characters", harnessErr.ErrInvalidInput, store.MaxPersona)
	}
	return e.memoryStore.SetPersona(text)
}
