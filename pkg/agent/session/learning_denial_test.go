package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/memory"
)

func denyToolCall(t *testing.T, s *InfaiAgentSession, call contracts.ToolCall, conclusion contracts.ApprovalConclusion) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- s.performHITL(s.ctx, s.meta.ID, &call) }()

	var pending *pendingApproval
	for deadline := time.Now().Add(2 * time.Second); pending == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no approval was requested")
		}
		s.mu.Lock()
		pending = s.pendingApproval
		s.mu.Unlock()
	}

	conclusion.ReqID, conclusion.Fingerprint = pending.request.ID, pending.request.Fingerprint
	if err := s.ResolveApproval(pending.request.ID, conclusion); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, harnessErr.ErrApprovalDenied) {
			t.Fatalf("approval result = %v, want a denial", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the denied call never returned")
	}
}

func TestDenialsInsideTheLearningLoopAreCorrections(t *testing.T) {
	s := newBareRuntimeSession(t, nil, nil, nil)
	s.meta.AgentKind = contracts.ExperienceLoopAgent
	s.stager = memory.NewExperienceLoopStager()

	denyToolCall(t, s, contracts.ToolCall{ID: "call-1", Function: contracts.Function{Name: contracts.AddMemoryTool}}, contracts.ApprovalConclusion{Decision: contracts.ApprovalDeny})
	denyToolCall(t, s, contracts.ToolCall{ID: "call-2", Function: contracts.Function{Name: contracts.ConcludeLearningsTool}}, contracts.ApprovalConclusion{Decision: contracts.ApprovalDenyWithReason, Reason: "wrong scope"})

	request, err := s.stager.Request(contracts.ToolCall{Function: contracts.Function{Name: contracts.ConcludeLearningsTool}})
	if err != nil {
		t.Fatal(err)
	}
	if request.Corrections != 2 {
		t.Fatalf("corrections = %d, want 2", request.Corrections)
	}
}

func TestDeniedLearnFromExperienceReachesTheEngine(t *testing.T) {
	s := newBareRuntimeSession(t, nil, nil, nil)
	hub := comms.NewAgentComms()
	if err := hub.RegisterSessionAgent(s.meta.ID); err != nil {
		t.Fatal(err)
	}
	s.aeComms = hub.NewSessionAgentComms(s.meta.ID)

	denyToolCall(t, s, contracts.ToolCall{ID: "call-1", Function: contracts.Function{Name: contracts.BashTool, Arguments: `{"command":"ls"}`}}, contracts.ApprovalConclusion{Decision: contracts.ApprovalDeny})
	denyToolCall(t, s, contracts.ToolCall{ID: "call-2", Function: contracts.Function{
		Name:      contracts.LearnFromExperienceTool,
		Arguments: `{"kind":"root_cause","observed":"the build hung","context":"ci","why_it_matters":"set a timeout"}`,
	}}, contracts.ApprovalConclusion{
		Decision: contracts.ApprovalDenyWithReason, Guidance: &contracts.LearningGuidance{Wrong: "known already", Instead: "skip repeats"},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	msg, err := hub.SubscribeForSessionAgentsEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var declined comms.LearnFromExperienceDeclined
	if err := json.Unmarshal(msg.Payload, &declined); err != nil {
		t.Fatal(err)
	}
	if msg.Kind != comms.AgentCommKindLearnFromExperienceDeclined || msg.From != s.meta.ID ||
		declined.Observed != "the build hung" || declined.Reason != "What is wrong: known already\nWhat to understand instead: skip repeats" {
		t.Fatalf("engine received %s from %s: %+v", msg.Kind, msg.From, declined)
	}
}

func TestLearnFromExperienceTakesOnlyApprovalOrGuidance(t *testing.T) {
	guidance := func(wrong, instead string) contracts.ApprovalConclusion {
		return contracts.ApprovalConclusion{Decision: contracts.ApprovalDenyWithReason, Guidance: &contracts.LearningGuidance{Wrong: wrong, Instead: instead}}
	}
	for name, tc := range map[string]struct {
		conclusion contracts.ApprovalConclusion
		accepted   bool
	}{
		"learn":               {contracts.ApprovalConclusion{Decision: contracts.ApprovalApprove}, true},
		"guidance at limits":  {guidance(strings.Repeat("é", contracts.MaxGuidanceWrong), strings.Repeat("é", contracts.MaxGuidanceInstead)), true},
		"only what is wrong":  {guidance("wrong", ""), true},
		"plain deny":          {contracts.ApprovalConclusion{Decision: contracts.ApprovalDeny}, false},
		"free text reason":    {contracts.ApprovalConclusion{Decision: contracts.ApprovalDenyWithReason, Reason: "no"}, false},
		"nothing is wrong":    {guidance("  ", "instead"), false},
		"wrong is too long":   {guidance(strings.Repeat("a", contracts.MaxGuidanceWrong+1), ""), false},
		"instead is too long": {guidance("wrong", strings.Repeat("a", contracts.MaxGuidanceInstead+1)), false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newBareRuntimeSession(t, nil, nil, nil)
			pending := &pendingApproval{
				request: contracts.ApprovalRequest{
					ID: s.meta.ID, Fingerprint: "f",
					ToolCall: contracts.ToolCall{Function: contracts.Function{Name: contracts.LearnFromExperienceTool}},
				},
				decision: make(chan contracts.ApprovalConclusion, 1),
			}
			s.pendingApproval = pending
			tc.conclusion.Fingerprint = "f"

			err := s.ResolveApproval(s.meta.ID, tc.conclusion)
			if (err == nil) != tc.accepted {
				t.Fatalf("accepted = %v, want %v: %v", err == nil, tc.accepted, err)
			}
			if stillOpen := s.pendingApproval == pending; stillOpen == tc.accepted {
				t.Fatalf("approval still open = %v after accepted = %v", stillOpen, tc.accepted)
			}
		})
	}
}
