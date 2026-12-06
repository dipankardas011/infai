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
