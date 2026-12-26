package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/memory"
)

func (s *InfaiAgentSession) memoryToolExecution(ctx context.Context, tc contracts.ToolCall) (string, error) {
	request, err := memory.ParseMemoryRequest(tc)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode memory request: %w", err)
	}

	answers := make(chan comms.MemoryResult, 1)
	unsubscribe, err := s.aeComms.Subscribe(comms.AgentCommKindMemoryResult, func(msg *comms.AgentComm) {
		if msg.ReplyFor == nil || *msg.ReplyFor != tc.ID {
			return
		}
		var answer comms.MemoryResult
		if err := json.Unmarshal(msg.Payload, &answer); err != nil {
			return
		}
		select {
		case answers <- answer:
		default:
		}
	})
	if err != nil {
		return "", fmt.Errorf("listen for the engine's memory answer: %w", err)
	}
	defer unsubscribe()

	if err := s.aeComms.Send(ctx, &comms.AgentComm{
		From:     s.meta.ID,
		Kind:     comms.AgentCommKindMemoryRequest,
		ReplyFor: &tc.ID,
		Payload:  payload,
	}); err != nil {
		return "", err
	}

	select {
	case answer := <-answers:
		if answer.Err != "" {
			return "", errors.New(answer.Err)
		}
		return answer.Output, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (s *InfaiAgentSession) recordLearningDenial(ctx context.Context, tc contracts.ToolCall, reason string) {
	report, err := memory.ParseLearnFromExperience(tc)
	if err != nil {
		s.l.WarnContext(ctx, "declined learning report is invalid", "session_id", s.meta.ID, "error", err)
		return
	}

	payload, err := json.Marshal(comms.LearnFromExperienceDeclined{Observed: report.Observed, Reason: reason})
	if err != nil {
		s.l.ErrorContext(ctx, "encode declined learning", "session_id", s.meta.ID, "error", err)
		return
	}

	if err := s.aeComms.Send(ctx, &comms.AgentComm{
		From:    s.meta.ID,
		Kind:    comms.AgentCommKindLearnFromExperienceDeclined,
		Payload: payload,
	}); err != nil {
		s.l.WarnContext(ctx, "report declined learning", "session_id", s.meta.ID, "error", err)
	}
}

func (s *InfaiAgentSession) learningToolExecution(ctx context.Context, tc contracts.ToolCall) (string, error) {
	if s.stager == nil {
		return "", errors.New("this session has no learning job somehow the experience_loop initialization has not got the stager state from engine")
	}

	if tc.Function.Name == contracts.CurrentStagedLearningsTool {
		if err := memory.ParseCurrentStaged(tc); err != nil {
			return "", err
		}
		out, err := json.Marshal(s.stager.Staged())
		if err != nil {
			return "", fmt.Errorf("encode staged learnings: %w", err)
		}
		return string(out), nil
	}

	request, err := s.stager.Request(tc)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("encode learning request: %w", err)
	}

	answers := make(chan memory.LearningResult, 1)
	unsubscribe, err := s.aeComms.Subscribe(comms.AgentCommKindLearningResult, func(msg *comms.AgentComm) {
		if msg.ReplyFor == nil || *msg.ReplyFor != tc.ID {
			return
		}
		var answer memory.LearningResult
		if err := json.Unmarshal(msg.Payload, &answer); err != nil {
			answer = memory.LearningResult{Err: fmt.Sprintf("decode the engine's learning answer: %v", err)}
		}
		select {
		case answers <- answer:
		default:
		}
	})
	if err != nil {
		return "", fmt.Errorf("listen for the engine's learning answer: %w", err)
	}
	defer unsubscribe()

	if err := s.aeComms.Send(ctx, &comms.AgentComm{
		From:     s.meta.ID,
		Kind:     comms.AgentCommKindLearningRequest,
		ReplyFor: &tc.ID,
		Payload:  payload,
	}); err != nil {
		return "", err
	}

	select {
	case answer := <-answers:
		if answer.Err != "" {
			return "", errors.New(answer.Err)
		}
		s.stager.Record(answer)
		return answer.Output, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
