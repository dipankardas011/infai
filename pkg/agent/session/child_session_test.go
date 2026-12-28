package session

import (
	"context"
	"strings"
	"testing"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/google/uuid"
)

func TestChildSessionsRefuseUserChanges(t *testing.T) {
	for _, kind := range []contracts.AgentKind{contracts.SidecarLoopAgent, contracts.ExperienceLoopAgent} {
		for name, change := range map[string]func(*InfaiAgentSession) error{
			"model":      func(s *InfaiAgentSession) error { return s.SetModel(newRuntimeTestModel(1000).specs) },
			"thinking":   func(s *InfaiAgentSession) error { return s.SetThinkingPattern("high") },
			"compaction": func(s *InfaiAgentSession) error { return s.ManualCompactChat(context.Background()) },
			"branch": func(s *InfaiAgentSession) error {
				_, err := s.SelectBranch(uuid.New())
				return err
			},
		} {
			t.Run(string(kind)+"/"+name, func(t *testing.T) {
				s := newBareRuntimeSession(t, nil, nil, nil)
				s.meta.AgentKind = kind
				startRuntimeSession(s)
				t.Cleanup(s.Close)

				err := change(s)
				if err == nil || !strings.Contains(err.Error(), string(kind)+" sessions cannot") {
					t.Fatalf("change was not refused for %s: %v", kind, err)
				}
			})
		}
	}
}
