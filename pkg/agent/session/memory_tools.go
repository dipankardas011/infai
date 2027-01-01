package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/prompts"
	"github.com/google/uuid"
)

// InjectedMemories returns the memories recalled onto the active history, with the newest text of each.
func (s *InfaiAgentSession) InjectedMemories() map[uuid.UUID]contracts.RecalledMemory {
	s.mu.Lock()
	defer s.mu.Unlock()

	injected := map[uuid.UUID]contracts.RecalledMemory{}
	for _, message := range s.activeTimeline {
		if message.MemoryRecall == nil {
			continue
		}
		for _, recalled := range message.MemoryRecall.Memories {
			injected[recalled.ID] = recalled
		}
	}
	return injected
}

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

func (s *InfaiAgentSession) prepareLearning(ctx context.Context, tc *contracts.ToolCall) (string, error) {
	call, err := memory.ParseLearnFromExperienceCall(*tc)
	if err != nil {
		return "", err
	}

	if call.NewReport == nil {
		heldReport, err := s.heldLearning.Take(call.ContinueToken)
		if err != nil {
			return "", err
		}
		return "", setLearningMode(tc, heldReport, heldReport.Mode)
	}

	report := *call.NewReport
	answer, err := s.queryLearningMode(ctx, tc.ID, report.Observed)
	if err != nil {
		s.l.WarnContext(ctx, "learning mode unknown, using guided", "call_id", tc.ID, "error", err)
		answer = comms.LearningModeQueryResp{Mode: contracts.GuidedLearning}
	}

	if len(answer.PastGuidance) == 0 {
		s.heldLearning.Clear()
		return "", setLearningMode(tc, report, answer.Mode)
	}

	report.Mode = answer.Mode // continue_token submits the report with this mode
	token, err := s.heldLearning.Hold(report)
	if err != nil {
		return "", err
	}

	return prompts.PastGuidance(answer.PastGuidance, token)
}

func (s *InfaiAgentSession) queryLearningMode(ctx context.Context, callID, observed string) (comms.LearningModeQueryResp, error) {
	payload, err := json.Marshal(comms.LearningModeQuery{Observed: observed})
	if err != nil {
		return comms.LearningModeQueryResp{}, fmt.Errorf("encode learning mode query: %w", err)
	}

	answers := make(chan comms.LearningModeQueryResp, 1)

	unsubscribe, err := s.aeComms.Subscribe(comms.AgentCommKindLearningModeQueryResp, func(msg *comms.AgentComm) {
		if msg.ReplyFor == nil || *msg.ReplyFor != callID {
			return
		}
		var answer comms.LearningModeQueryResp
		if err := json.Unmarshal(msg.Payload, &answer); err != nil {
			answer.Err = fmt.Sprintf("decode the engine's learning mode: %v", err)
		}
		answers <- answer
	})

	if err != nil {
		return comms.LearningModeQueryResp{}, fmt.Errorf("listen for the engine's learning mode: %w", err)
	}

	defer unsubscribe()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := s.aeComms.Send(ctx, &comms.AgentComm{
		From:     s.meta.ID,
		Kind:     comms.AgentCommKindLearningModeQuery,
		ReplyFor: &callID,
		Payload:  payload,
	}); err != nil {
		return comms.LearningModeQueryResp{}, err
	}

	select {
	case answer := <-answers:
		if answer.Err != "" {
			return comms.LearningModeQueryResp{}, errors.New(answer.Err)
		}
		return answer, nil
	case <-ctx.Done():
		return comms.LearningModeQueryResp{}, ctx.Err()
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

func (s *InfaiAgentSession) ReportedObservation() string { return s.reportedObservation }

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

	if tc.Function.Name == contracts.ClearStagedLearningsTool {
		if err := memory.ParseClearStaged(tc); err != nil {
			return "", err
		}
		if err := s.stager.Clear(); err != nil {
			return "", err
		}
		return "the staged draft is now empty", nil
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
