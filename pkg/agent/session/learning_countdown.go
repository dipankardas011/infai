package session

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/google/uuid"
)

const selfLearningCountdown = 30 * time.Second

func setLearningMode(tc *contracts.ToolCall, report contracts.LearnFromExperienceArgs, mode contracts.LearningMode) error {
	report.Mode = mode
	arguments, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode learning mode: %w", err)
	}
	tc.Function.Arguments = string(arguments)
	return nil
}

func isSelfLearningCall(tc contracts.ToolCall) bool {
	if tc.Function.Name != contracts.LearnFromExperienceTool {
		return false
	}
	report, err := memory.ParseLearnFromExperience(tc)
	return err == nil && report.Mode == contracts.SelfLearning
}

func (s *InfaiAgentSession) holdLearningCountdown(id uuid.UUID, fingerprint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pending := s.pendingApproval
	switch {
	case pending == nil, pending.request.ID != id:
		return errors.New("approval not found or already resolved")
	case subtle.ConstantTimeCompare([]byte(pending.request.Fingerprint), []byte(fingerprint)) != 1:
		return errors.New("invalid approval fingerprint")
	case pending.request.ExpiresAt == nil:
		return errors.New("this approval has no countdown to hold")
	}

	report, err := memory.ParseLearnFromExperience(pending.request.ToolCall)
	if err != nil {
		return err
	}
	if err := setLearningMode(&pending.request.ToolCall, report, contracts.GuidedLearning); err != nil {
		return err
	}
	pending.request.ExpiresAt = nil

	request := pending.request
	s.notifySubscribers(contracts.EventStream{Kind: contracts.EventApprovalRequested, Timestamp: time.Now().UTC(), HITLCall: &request})
	return nil
}

func (s *InfaiAgentSession) approveExpiredLearning(pending *pendingApproval) {
	s.mu.Lock()
	if s.pendingApproval != pending || pending.request.ExpiresAt == nil {
		s.mu.Unlock()
		return
	}
	s.pendingApproval = nil
	request := pending.request
	s.mu.Unlock()

	decision := contracts.ApprovalConclusion{
		ReqID:       request.ID,
		Fingerprint: request.Fingerprint,
		Decision:    contracts.ApprovalApprove,
	}
	s.publish(contracts.EventStream{Kind: contracts.EventApprovalResolved, Timestamp: time.Now().UTC(), HITLCall: &request, HITLResult: &decision})
	pending.decision <- decision
}
