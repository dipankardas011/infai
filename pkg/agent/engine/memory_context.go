package engine

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/prompts"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

func (e *InfaiAgentEngine) memoryContext(projectID uuid.UUID) prompts.MemoryContext {
	var mc prompts.MemoryContext
	if persona, err := e.memoryStore.Persona(); err != nil {
		e.bgLogger.Warn("persona left out of the system prompt", "error", err)
	} else {
		mc.Persona = persona
	}
	brief, err := e.memoryStore.ReadProjectBrief(projectID)
	switch {
	case err == nil:
		mc.Brief, mc.BriefRevision = brief.Render(), brief.Revision
	case errors.Is(err, os.ErrNotExist):
	default:
		e.bgLogger.Warn("project brief left out of the system prompt", "error", err)
	}
	return mc
}

func (e *InfaiAgentEngine) Persona() (string, error) {
	return e.memoryStore.Persona()
}

func (e *InfaiAgentEngine) SetPersona(text string) error {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > store.MaxPersona {
		return fmt.Errorf("%w: persona must be 1-%d characters", harnessErr.ErrInvalidInput, store.MaxPersona)
	}
	return e.memoryStore.SetPersona(text)
}
