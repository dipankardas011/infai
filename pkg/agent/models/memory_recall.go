package models

import (
	"slices"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

// withMemoryRecall appends each message's recall block to its text, the form
// a provider reads. The caller's history keeps the structured recall.
func withMemoryRecall(messages []contracts.ChatMessage) ([]contracts.ChatMessage, error) {
	expanded := slices.Clone(messages)
	for i, m := range expanded {
		if m.MemoryRecall == nil {
			continue
		}
		block, err := m.MemoryRecall.XML()
		if err != nil {
			return nil, err
		}
		content := m.Text() + "\n\n" + block
		expanded[i].Content = &content
		expanded[i].MemoryRecall = nil
	}
	return expanded, nil
}
