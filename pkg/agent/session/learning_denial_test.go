package session

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/memory"
)

func denyToolCall(t *testing.T, s *InfaiAgentSession, call contracts.ToolCall, decision contracts.ApprovalDecision, reason string) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- s.performHITL(s.ctx, s.meta.ID, call) }()

	var pending *pendingApproval
	for deadline := time.Now().Add(2 * time.Second); pending == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no approval was requested")
		}
		s.mu.Lock()
		pending = s.pendingApproval
		s.mu.Unlock()
	}

	if err := s.ResolveApproval(pending.request.ID, contracts.ApprovalConclusion{
		ReqID: pending.request.ID, Fingerprint: pending.request.Fingerprint, Decision: decision, Reason: reason,
	}); err != nil {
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

	denyToolCall(t, s, contracts.ToolCall{ID: "call-1", Function: contracts.Function{Name: contracts.AddMemoryTool}}, contracts.ApprovalDeny, "")
	denyToolCall(t, s, contracts.ToolCall{ID: "call-2", Function: contracts.Function{Name: contracts.ConcludeLearningsTool}}, contracts.ApprovalDenyWithReason, "wrong scope")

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

	denyToolCall(t, s, contracts.ToolCall{ID: "call-1", Function: contracts.Function{Name: contracts.BashTool, Arguments: `{"command":"ls"}`}}, contracts.ApprovalDeny, "")
	denyToolCall(t, s, contracts.ToolCall{ID: "call-2", Function: contracts.Function{
		Name:      contracts.LearnFromExperienceTool,
		Arguments: `{"kind":"root_cause","observed":"the build hung","context":"ci","why_it_matters":"set a timeout"}`,
	}}, contracts.ApprovalDenyWithReason, "known already")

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
		declined.Observed != "the build hung" || declined.Reason != "known already" {
		t.Fatalf("engine received %s from %s: %+v", msg.Kind, msg.From, declined)
	}
}
