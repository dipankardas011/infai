package auditor

import (
	"fmt"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
)

type HITLPolicy struct {
	Name         string
	ToolMappings map[contracts.ToolType]PolicyDecision
}

type PolicyDecision string

const (
	DenyPolicy  PolicyDecision = "deny"
	HumanPolicy PolicyDecision = "human"
	AllowPolicy PolicyDecision = "allow"
)
const DefaultHITLPolicyName = "default"

func (p PolicyDecision) String() string { return string(p) }

func TranslateToHITLPolicy(name string, config contracts.HITLPolicyConfig) (*HITLPolicy, error) {
	mappings := make(map[contracts.ToolType]PolicyDecision)
	for tool, decisionStr := range config {
		if contracts.ToolType(tool) == contracts.LearnFromExperienceTool { // LOCKED as its a special tool call which is not customized
			continue
		}
		switch PolicyDecision(decisionStr) {
		case DenyPolicy, AllowPolicy, HumanPolicy:
			mappings[contracts.ToolType(tool)] = PolicyDecision(decisionStr)
		default:
			return nil, fmt.Errorf("policy %q, tool %q: got: %s", name, tool, decisionStr)
		}
	}
	return &HITLPolicy{
		Name:         name,
		ToolMappings: mappings,
	}, nil
}

// NewDefaultHITLPolicy is the built-in policy. It lives in code and cannot
// be replaced from tools.json.
func NewDefaultHITLPolicy() *HITLPolicy {
	return &HITLPolicy{
		Name: DefaultHITLPolicyName,
		ToolMappings: map[contracts.ToolType]PolicyDecision{
			contracts.ReadTool:          AllowPolicy,
			contracts.ListTool:          AllowPolicy,
			contracts.GlobTool:          AllowPolicy,
			contracts.GrepTool:          AllowPolicy,
			contracts.GitStatusTool:     AllowPolicy,
			contracts.WriteTool:         HumanPolicy,
			contracts.EditTool:          HumanPolicy,
			contracts.BashTool:          HumanPolicy,
			contracts.ReadSkillTool:     AllowPolicy,
			contracts.TaskChecklistTool: AllowPolicy,
			contracts.WebFetchTool:      HumanPolicy,
			contracts.WebSearchTool:     HumanPolicy,

			contracts.LearnFromExperienceTool: HumanPolicy,
			contracts.RecallMemoriesTool:      AllowPolicy,
			contracts.InspectMemoryTool:       AllowPolicy,

			contracts.BrowserClientsTool:  AllowPolicy,
			contracts.BrowserNavigateTool: HumanPolicy,
			contracts.BrowserReadTool:     AllowPolicy,
			contracts.BrowserActTool:      HumanPolicy,
			contracts.BrowserScrollTool:   AllowPolicy,

			contracts.DelegateBackgroundSidecarLoopTool: HumanPolicy,
			contracts.DelegateSidecarLoopTool:           HumanPolicy,

			contracts.MCPToolWildcard: HumanPolicy,
		},
	}
}

func GuidedLearningPolicy() *HITLPolicy {
	return &HITLPolicy{
		Name: string(contracts.GuidedLearning),
		ToolMappings: map[contracts.ToolType]PolicyDecision{
			contracts.SearchSimilarMemoriesTool:    AllowPolicy,
			contracts.SearchSimilarExperiencesTool: AllowPolicy,
			contracts.GetMemoryTool:                AllowPolicy,
			contracts.InfoExperienceTool:           AllowPolicy,
			contracts.GetProjectBriefTool:          AllowPolicy,
			contracts.CurrentStagedLearningsTool:   AllowPolicy,
			contracts.ClearStagedLearningsTool:     AllowPolicy,

			contracts.UpdateProjectBriefTool: HumanPolicy,
			contracts.AddMemoryTool:          HumanPolicy,
			contracts.UpdateMemoryTool:       HumanPolicy,
			contracts.DeleteMemoryTool:       HumanPolicy,
			contracts.AddExperienceTool:      HumanPolicy,
			contracts.DeleteExperienceTool:   HumanPolicy,
			contracts.ConcludeLearningsTool:  HumanPolicy,
		},
	}
}

func SelfLearningPolicy() *HITLPolicy {
	return &HITLPolicy{
		Name: string(contracts.SelfLearning),
		ToolMappings: map[contracts.ToolType]PolicyDecision{
			contracts.SearchSimilarMemoriesTool:    AllowPolicy,
			contracts.SearchSimilarExperiencesTool: AllowPolicy,
			contracts.GetMemoryTool:                AllowPolicy,
			contracts.InfoExperienceTool:           AllowPolicy,
			contracts.GetProjectBriefTool:          AllowPolicy,
			contracts.CurrentStagedLearningsTool:   AllowPolicy,
			contracts.ClearStagedLearningsTool:     AllowPolicy,

			// NOTE: as we gain confidence with how the self learning is moving we can give it more and more autonomous cap.
			contracts.AddMemoryTool:          AllowPolicy,
			contracts.UpdateMemoryTool:       AllowPolicy,
			contracts.AddExperienceTool:      AllowPolicy,
			contracts.ConcludeLearningsTool:  AllowPolicy,
			contracts.UpdateProjectBriefTool: HumanPolicy,
			contracts.DeleteMemoryTool:       HumanPolicy,
			contracts.DeleteExperienceTool:   HumanPolicy,
		},
	}
}

func (perm *HITLPolicy) Check(tool contracts.ToolType) PolicyDecision {
	if policy, ok := perm.ToolMappings[tool]; ok {
		return policy
	}
	// MCP tools share a single wildcard entry so one decision covers every
	// server-provided tool without listing each by name.
	if contracts.IsMCPTool(string(tool)) {
		if policy, ok := perm.ToolMappings[contracts.MCPToolWildcard]; ok {
			return policy
		}
	}
	return HumanPolicy
}
