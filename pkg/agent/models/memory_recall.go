package models

import (
	"slices"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

// withHarnessBlocks appends each message's recall, brief-update and
// learning-job blocks to its text, the form a provider reads. The caller's
// history keeps the structured fields.
func withHarnessBlocks(messages []contracts.ChatMessage) ([]contracts.ChatMessage, error) {
	expanded := slices.Clone(messages)
	for i, m := range expanded {
		var blocks []string
		if m.MemoryRecall != nil {
			block, err := m.MemoryRecall.XML()
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, block)
		}
		if m.ProjectBriefUpdate != nil {
			block, err := m.ProjectBriefUpdate.XML()
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, block)
		}
		if m.LearningJob != nil {
			block, err := m.LearningJob.XML()
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, block)
		}
		if len(blocks) == 0 {
			continue
		}
		if m.Text() != "" {
			blocks = slices.Insert(blocks, 0, m.Text())
		}
		content := strings.Join(blocks, "\n\n")
		expanded[i].Content = &content
		expanded[i].MemoryRecall = nil
		expanded[i].ProjectBriefUpdate = nil
		expanded[i].LearningJob = nil
	}
	return expanded, nil
}
