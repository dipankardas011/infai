package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/actuators"
	"github.com/dipankardas011/infai/pkg/agent/auditor"
	"github.com/dipankardas011/infai/pkg/agent/browser"
	"github.com/dipankardas011/infai/pkg/agent/comms"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/delegate"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/ds"
	"github.com/google/uuid"
)

func (s *InfaiAgentSession) configureFileTools() {
	s.availableTools = append(s.availableTools,
		actuators.ReadTool(),
		actuators.ListTool(),
		actuators.GlobTool(),
		actuators.GrepTool(),
		actuators.GitStatusTool(),
		actuators.WriteTool(),
		actuators.EditTool(),
		actuators.BashTool(),
	)
}

func (s *InfaiAgentSession) configureMemoryTools() {
	if s.meta.AgentKind == contracts.ExperienceLoopAgent {
		s.availableTools = append(s.availableTools, memory.ExperienceLoopTools()...)
		return
	}
	memoryTools := []contracts.Tool{}
	memoryTools = append(memoryTools, memory.ReadSkillTool(), memory.TaskChecklistTool())

	switch s.meta.AgentKind {
	case contracts.InteractiveAgent:
		memoryTools = append(memoryTools, memory.LearnFromExperienceTool(), memory.RecallMemoriesTool(), memory.InspectMemoryTool())
	}

	if s.skillRegistry != nil {
		s.availableSkills = s.skillRegistry.Skills()
	}

	s.availableTools = append(s.availableTools, memoryTools...)
}

func (s *InfaiAgentSession) configureDelegationTools() {
	if s.meta.AgentKind != contracts.InteractiveAgent {
		return
	}
	s.availableTools = append(s.availableTools, delegate.DelegateSidecarLoopTool(), delegate.DelegateBackgroundSidecarLoopTool())
}

func (s *InfaiAgentSession) configureWebTools() {
	s.availableTools = append(s.availableTools, actuators.WebFetchTool(), actuators.WebSearchTool())
}

func (s *InfaiAgentSession) configureBrowserTools() {
	if s.browser == nil {
		return
	}
	s.availableTools = append(s.availableTools, browser.Tools()...)
}

func (s *InfaiAgentSession) closeMCPManager() {
	if s.mcpManager != nil {
		err := s.mcpManager.Close()
		if err != nil {
			s.l.ErrorContext(s.ctx, "mcp manager close error", "error", err)
		}
	}
}

func (s *InfaiAgentSession) RenderPrompt(server, name string, arguments map[string]string) ([]contracts.ChatMessage, error) {
	return s.mcpManager.RenderPrompt(s.ctx, server, name, arguments)
}

func (s *InfaiAgentSession) configureMCPTools(mcpServers map[string]contracts.MCPServerConfig) error {
	mcpManager, err := actuators.NewMCPManager(s.ctx, s.meta.Cwd, s.l, mcpServers, s.MCPElicit)
	if err != nil {
		return fmt.Errorf("configure MCP tools: %w", err)
	}
	s.mcpManager = mcpManager

	mcpToolCalls := mcpManager.Tools()
	toolCallNames := ds.NewSet[string]()
	for _, tool := range s.availableTools {
		toolCallNames.Add(tool.Name)
	}

	// The manager has already connected every server, and closing it is the only
	// thing that stops them (§ go-sdk: ctx does not), so a rejected session has
	// to close what it built before it returns.
	for _, tool := range mcpToolCalls {
		if toolCallNames.Exists(tool.Name) {
			s.closeMCPManager()
			s.mcpManager = nil
			return fmt.Errorf("MCP tool %q is already offered by this session", tool.Name)
		}
		toolCallNames.Add(tool.Name)
	}

	for _, tool := range mcpToolCalls {
		s.availableTools = append(s.availableTools, tool)
	}
	return nil
}

func (s *InfaiAgentSession) runTurnCancelable(ctx context.Context, run func(context.Context) error) (err error, canceled bool) {
	toolCtx, cancel := context.WithCancelCause(ctx)
	go func() {
		select {
		case <-s.userCancellation:
			cancel(harnessErr.ErrTurnCanceled)
		case <-toolCtx.Done():
		}
	}()

	err = run(toolCtx)
	canceled = errors.Is(context.Cause(toolCtx), harnessErr.ErrTurnCanceled)
	cancel(nil)
	return err, canceled
}

func (s *InfaiAgentSession) GenToolCallDispatchHandler() func([]contracts.ToolCall) ([]contracts.ChatMessage, bool) {

	checkIfAllowedToolCall := func(tc contracts.ToolCall) bool {
		if len(s.availableTools) == 0 {
			return false
		}
		for _, tool := range s.availableTools {
			if tool.Name == string(tc.Function.Name) {
				return true
			}
		}
		return false
	}

	return func(tcs []contracts.ToolCall) ([]contracts.ChatMessage, bool) {
		toolMessages := make([]contracts.ChatMessage, 0, len(tcs))
		turnCanceled := false
		learningCalled := false
		caller := delegate.Caller{
			SessionID: s.meta.ID,
			Comms:     s.aeComms,
			Cancelled: s.userCancellation,
		}
		foregroundIDs := []uuid.UUID{}
		foregroundCalls := []contracts.ToolCall{}

		for _, tc := range tcs {
			if turnCanceled {
				status := contracts.ToolExecutionDenied
				content := contracts.NewToolExecutionError(
					tc.Function.Name,
					"turn_canceled",
					"the turn was canceled by the user before this tool ran",
					contracts.ResponsibilityUser,
					nil,
				).Error()
				toolMessages = append(toolMessages, contracts.NewToolMessage(tc.ID, content, status))
				s.publish(contracts.EventStream{
					Kind:      contracts.EventToolResult,
					Timestamp: time.Now().UTC(),
					ToolResult: &contracts.ToolExecutionResult{
						Status:   status,
						CallID:   tc.ID,
						CallName: tc.Function.Name,
						Error:    content,
					},
				})
				continue
			}

			policy := s.policyDecision(tc.Function.Name)
			if !checkIfAllowedToolCall(tc) {
				policy = auditor.DenyPolicy
			}

			s.l.DebugContext(s.ctx, "tool call received",
				"agent_id", s.meta.ID,
				"call_id", tc.ID,
				"tool", tc.Function.Name,
				"policy", policy.String(),
			)

			// Pre Dispatch!
			switch tc.Function.Name {
			case contracts.LearnFromExperienceTool: // As sel_learning mode needs to be communicated via the HITL!
				guidance, err := "", errors.New("learn_from_experience: one report per reply; send this one in your next reply")
				if !learningCalled {
					learningCalled = true
					guidance, err = s.prepareLearning(s.ctx, &tc)
				}

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
				}

				if err != nil || guidance != "" {
					content := guidance
					result.Output = content

					if err != nil {
						content = err.Error()
						result.Status = contracts.ToolExecutionError
						result.Error = content
					}
					toolMessages = append(toolMessages, contracts.NewToolMessage(tc.ID, content, result.Status))
					s.publish(contracts.EventStream{
						Kind:       contracts.EventToolResult,
						Timestamp:  time.Now().UTC(),
						ToolResult: &result,
					})
					continue
				}
			}

			status := contracts.ToolExecutionSuccess
			content := ""
			var toolImages []contracts.ImageInput

			switch policy {
			case auditor.DenyPolicy:
				s.l.InfoContext(s.ctx, "tool call denied",
					"agent_id", s.meta.ID,
					"call_id", tc.ID,
					"tool", tc.Function.Name,
				)
				status = contracts.ToolExecutionDenied
				content = "tool execution was denied by session policy"
				toolMessages = append(toolMessages, contracts.NewToolMessageWithImages(tc.ID, content, status, toolImages))
				s.publish(contracts.EventStream{
					Kind:      contracts.EventToolResult,
					Timestamp: time.Now().UTC(),
					ToolResult: &contracts.ToolExecutionResult{
						Status:   status,
						CallID:   tc.ID,
						CallName: tc.Function.Name,
						Error:    content,
					},
				})
				continue

			case auditor.HumanPolicy:
				s.l.InfoContext(s.ctx, "tool call HITL",
					"agent_id", s.meta.ID,
					"call_id", tc.ID,
					"tool", tc.Function.Name,
				)

				if err := s.performHITL(s.ctx, s.meta.ID, &tc); err != nil {
					if errors.Is(err, harnessErr.ErrTurnCanceled) {
						turnCanceled = true
						status = contracts.ToolExecutionDenied
						content = contracts.NewToolExecutionError(
							tc.Function.Name,
							"turn_canceled",
							"the turn was canceled by the user before this tool ran",
							contracts.ResponsibilityUser,
							err,
						).Error()
					} else if errors.Is(err, harnessErr.ErrApprovalDenied) {
						status = contracts.ToolExecutionDenied
					} else if errors.Is(err, context.Canceled) {
						status = contracts.ToolExecutionError
						content = "tool execution was canceled by the user before completion"
					} else {
						status = contracts.ToolExecutionError
					}
					if content == "" {
						content = err.Error()
					}
					s.publish(contracts.EventStream{
						Kind:      contracts.EventToolResult,
						Timestamp: time.Now().UTC(),
						ToolResult: &contracts.ToolExecutionResult{
							Status:   status,
							CallID:   tc.ID,
							CallName: tc.Function.Name,
							Error:    content,
						},
					})
					toolMessages = append(toolMessages, contracts.NewToolMessageWithImages(tc.ID, content, status, toolImages))
					continue
				}

			case auditor.AllowPolicy:
				s.l.InfoContext(s.ctx, "tool call allowed",
					"agent_id", s.meta.ID,
					"call_id", tc.ID,
					"tool", tc.Function.Name,
				)
			}

			switch tc.Function.Name {
			case contracts.ReadTool:
				output, err := s.fileManager.ReadExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.WriteTool:
				output, err := s.fileManager.WriteExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.EditTool:
				output, err := s.fileManager.EditExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.GlobTool:
				output, err := s.fileManager.GlobExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.ListTool:
				output, err := s.fileManager.ListExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.GrepTool:
				output, err := s.fileManager.GrepExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.GitStatusTool:
				output, err := s.fileManager.GitStatusExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.BashTool:
				var output string
				err, canceled := s.runTurnCancelable(s.ctx, func(ctx context.Context) error {
					var runErr error
					output, runErr = s.fileManager.BashExecution(ctx, tc)
					return runErr
				})

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if canceled {
					turnCanceled = true
					status = contracts.ToolExecutionDenied
					content = contracts.NewToolExecutionError(
						tc.Function.Name,
						"turn_canceled",
						"the turn was canceled by the user while the command was running",
						contracts.ResponsibilityUser,
						harnessErr.ErrTurnCanceled,
					).Error()
					result.Status = status
					result.Output = ""
					result.Error = content
				} else if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.ReadSkillTool:
				output, err := s.skillRegistry.LoadSkillExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
					Output:   output,
				}
				eventResult := result
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
					eventResult.Error = content
					eventResult.Status = contracts.ToolExecutionError
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventSkillLoad,
					Timestamp:  time.Now().UTC(),
					ToolResult: &eventResult,
				})

			case contracts.TaskChecklistTool:
				output, err := s.taskChecklist.TaskChecklistExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
					Output:   output,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolTaskCheckList,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.SearchSimilarMemoriesTool, contracts.SearchSimilarExperiencesTool,
				contracts.GetMemoryTool, contracts.InfoExperienceTool, contracts.GetProjectBriefTool,
				contracts.UpdateProjectBriefTool, contracts.CurrentStagedLearningsTool, contracts.ClearStagedLearningsTool,
				contracts.AddMemoryTool, contracts.UpdateMemoryTool, contracts.DeleteMemoryTool,
				contracts.AddExperienceTool, contracts.DeleteExperienceTool, contracts.ConcludeLearningsTool:
				var output string
				err, canceled := s.runTurnCancelable(s.ctx, func(ctx context.Context) error {
					var runErr error
					output, runErr = s.learningToolExecution(ctx, tc)
					return runErr
				})

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
					Output:   output,
				}

				switch {
				case canceled:
					turnCanceled = true
					status = contracts.ToolExecutionDenied
					content = contracts.NewToolExecutionError(
						contracts.ToolType(tc.Function.Name),
						"turn_canceled",
						"the turn was canceled by the user while the learning tool was running",
						contracts.ResponsibilityUser,
						harnessErr.ErrTurnCanceled,
					).Error()
					result.Output = ""
					result.Status = status
					result.Error = content
				case err != nil:
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = status
					result.Error = content
				default:
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.LearnFromExperienceTool:
				learningID, err := delegate.RequestLearning(s.ctx, caller, tc)
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					if errors.Is(err, harnessErr.ErrTurnCanceled) {
						turnCanceled = true
					}
				} else {
					foregroundIDs = append(foregroundIDs, learningID)
					foregroundCalls = append(foregroundCalls, tc)
					continue
				}

				result := contracts.ToolExecutionResult{
					Status:   status,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
					Error:    content,
				}
				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.RecallMemoriesTool, contracts.InspectMemoryTool:
				var output string
				err, canceled := s.runTurnCancelable(s.ctx, func(ctx context.Context) error {
					var runErr error
					output, runErr = s.memoryToolExecution(ctx, tc)
					return runErr
				})

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
					Output:   output,
				}
				switch {
				case canceled:
					turnCanceled = true
					status = contracts.ToolExecutionDenied
					content = contracts.NewToolExecutionError(
						contracts.ToolType(tc.Function.Name),
						"turn_canceled",
						"the turn was canceled by the user while the memory tool was running",
						contracts.ResponsibilityUser,
						harnessErr.ErrTurnCanceled,
					).Error()
					result.Output = ""
					result.Status = status
					result.Error = content
				case err != nil:
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = status
					result.Error = content
				default:
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})
			case contracts.WebFetchTool:
				output, err := s.fileManager.WebFetchExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})
			case contracts.WebSearchTool:
				output, err := s.fileManager.WebSearchExecution(s.ctx, tc)

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output,
					CallName: tc.Function.Name,
				}
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})
			case contracts.BrowserClientsTool, contracts.BrowserNavigateTool, contracts.BrowserReadTool,
				contracts.BrowserActTool, contracts.BrowserScrollTool:
				sessionName := s.sessionName()
				var output browser.Output
				err, canceled := s.runTurnCancelable(s.ctx, func(ctx context.Context) error {
					var runErr error
					output, runErr = s.browser.Execute(ctx, sessionName, tc)
					return runErr
				})

				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					Output:   output.Text,
					CallName: tc.Function.Name,
				}
				if canceled {
					turnCanceled = true
					status = contracts.ToolExecutionDenied
					content = contracts.NewToolExecutionError(
						tc.Function.Name,
						"turn_canceled",
						"the turn was canceled by the user while the browser action was running",
						contracts.ResponsibilityUser,
						harnessErr.ErrTurnCanceled,
					).Error()
					result.Status = status
					result.Output = ""
					result.Error = content
				} else if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					result.Status = contracts.ToolExecutionError
					result.Error = content
				} else {
					content = output.Text
					toolImages = output.Images
				}

				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			case contracts.DelegateSidecarLoopTool, contracts.DelegateBackgroundSidecarLoopTool:
				sidecarID, agentName, err := delegate.RequestSidecar(s.ctx, caller, tc)
				if err != nil {
					status = contracts.ToolExecutionError
					content = err.Error()
					if errors.Is(err, harnessErr.ErrTurnCanceled) {
						turnCanceled = true
					}
				} else if tc.Function.Name == contracts.DelegateSidecarLoopTool {
					foregroundIDs = append(foregroundIDs, sidecarID)
					foregroundCalls = append(foregroundCalls, tc)
					continue
				} else {
					s.TrackBackgroundSidecar(sidecarID, agentName)
					content = delegate.GraftedMessageForBackgroundSidecarLoop(agentName, sidecarID)
				}

				result := contracts.ToolExecutionResult{
					Status:   status,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
				}
				if err != nil {
					result.Error = content
				} else {
					result.Output = content
				}
				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})

			default:
				result := contracts.ToolExecutionResult{
					Status:   contracts.ToolExecutionSuccess,
					CallID:   tc.ID,
					CallName: tc.Function.Name,
				}

				if !s.mcpManager.HasTool(tc.Function.Name) {
					status = contracts.ToolExecutionError
					content = contracts.NewToolExecutionError(
						tc.Function.Name,
						"unknown_tool",
						"the requested tool is not available in this session",
						contracts.ResponsibilityAgent,
						nil,
					).Error()
				} else {
					var output string
					err, canceled := s.runTurnCancelable(s.ctx, func(ctx context.Context) error {
						var runErr error
						output, runErr = s.mcpManager.Execute(ctx, tc)
						return runErr
					})

					result.Output = output
					if canceled {
						turnCanceled = true
						status = contracts.ToolExecutionDenied
						content = contracts.NewToolExecutionError(
							tc.Function.Name,
							"turn_canceled",
							"the turn was canceled by the user while the mcp_call was running",
							contracts.ResponsibilityUser,
							harnessErr.ErrTurnCanceled,
						).Error()
						result.Output = ""
					} else if err != nil {
						status = contracts.ToolExecutionError
						content = err.Error()
					} else {
						content = output
					}
				}
				result.Status = status
				if status != contracts.ToolExecutionSuccess {
					result.Error = content
				}
				s.publish(contracts.EventStream{
					Kind:       contracts.EventToolResult,
					Timestamp:  time.Now().UTC(),
					ToolResult: &result,
				})
			}

			toolMessages = append(toolMessages, contracts.NewToolMessageWithImages(tc.ID, content, status, toolImages))
		}

		if len(foregroundIDs) > 0 {
			answers, waitErr := delegate.WaitForChildren(
				s.ctx,
				caller,
				foregroundIDs,
				func(response comms.DelegatedTaskResponse) {
					idx := slices.Index(foregroundIDs, response.From)
					if idx == -1 {
						return
					}
					call := foregroundCalls[idx]
					content, err := delegate.ChildResultAsToolResult(response)
					result := contracts.ToolExecutionResult{
						Status:   contracts.ToolExecutionSuccess,
						CallID:   call.ID,
						CallName: call.Function.Name,
						Output:   content,
					}
					if err != nil {
						result.Status = contracts.ToolExecutionError
						result.Output = ""
						result.Error = err.Error()
					}
					s.publish(contracts.EventStream{
						Kind:       contracts.EventToolResult,
						Timestamp:  time.Now().UTC(),
						ToolResult: &result,
					})
				},
			)

			for i, sidecarID := range foregroundIDs {
				call := foregroundCalls[i]
				status := contracts.ToolExecutionSuccess
				content := ""

				if response, ok := answers[sidecarID]; ok {
					var err error
					content, err = delegate.ChildResultAsToolResult(response)
					if err != nil {
						status = contracts.ToolExecutionError
						content = err.Error()
					}
				} else {
					status = contracts.ToolExecutionError
					content = "the agent did not answer"
					if waitErr != nil {
						content = waitErr.Error()
						if errors.Is(waitErr, harnessErr.ErrTurnCanceled) {
							turnCanceled = true
							status = contracts.ToolExecutionDenied
							content = contracts.NewToolExecutionError(
								call.Function.Name,
								"turn_canceled",
								"the turn was canceled by the user while waiting for the agent",
								contracts.ResponsibilityUser,
								waitErr,
							).Error()
						}
					}
				}

				if _, answered := answers[sidecarID]; !answered {
					s.publish(contracts.EventStream{
						Kind:      contracts.EventToolResult,
						Timestamp: time.Now().UTC(),
						ToolResult: &contracts.ToolExecutionResult{
							Status:   status,
							CallID:   call.ID,
							CallName: call.Function.Name,
							Error:    content,
						},
					})
				}
				toolMessages = append(toolMessages, contracts.NewToolMessage(call.ID, content, status))
			}
		}

		return toolMessages, turnCanceled
	}
}

func (s *InfaiAgentSession) performHITL(ctx context.Context, agentID uuid.UUID, call *contracts.ToolCall) error {
	approvalID, err := uuid.NewV7()
	if err != nil {
		return err
	}

	fingerprintInput := approvalID.String() + s.meta.ID.String() + agentID.String() + call.ID + string(call.Function.Name) + call.Function.Arguments
	hash := sha256.Sum256([]byte(fingerprintInput))
	fingerprint := hex.EncodeToString(hash[:])

	request := contracts.ApprovalRequest{
		ID:          approvalID,
		SessionID:   s.meta.ID,
		ToolCall:    *call,
		Fingerprint: fingerprint,
		CreatedAt:   time.Now().UTC(),
	}
	if isSelfLearningCall(*call) {
		expiresAt := request.CreatedAt.Add(selfLearningCountdown)
		request.ExpiresAt = &expiresAt
	}

	pending := &pendingApproval{
		request:  request,
		decision: make(chan contracts.ApprovalConclusion, 1),
	}

	s.mu.Lock()

	if len(s.userCancellation) > 0 {
		s.mu.Unlock()
		return harnessErr.ErrTurnCanceled
	}

	if s.pendingApproval != nil {
		s.mu.Unlock()
		return errors.New("another tool approval is already pending")
	}

	pending.request.SessionName = s.meta.Name
	request = pending.request
	s.pendingApproval = pending
	s.mu.Unlock()

	s.publish(contracts.EventStream{Kind: contracts.EventApprovalRequested, Timestamp: time.Now().UTC(), HITLCall: &request})

	s.l.InfoContext(ctx, "tool approval requested",
		"approval_id", request.ID,
		"session_id", request.SessionID,
		"tool", request.ToolCall.Function.Name,
	)

	s.browserApprovalOpened(ctx, request)

	if request.ExpiresAt != nil {
		timer := time.AfterFunc(time.Until(*request.ExpiresAt), func() { s.approveExpiredLearning(pending) })
		defer timer.Stop()
	}

	var decision contracts.ApprovalConclusion
	defer func() { s.browserApprovalClosed(request, decision) }()
	select {
	case decision = <-pending.decision:
	case <-ctx.Done():
		s.mu.Lock()
		if s.pendingApproval != pending {
			s.mu.Unlock()
			decision = <-pending.decision
			break
		}
		s.pendingApproval = nil
		s.mu.Unlock()

		// Recorded on the same variable the deferred notify reads, so the panel
		// never learns of a resolution without a decision.
		decision = contracts.ApprovalConclusion{
			ReqID:       request.ID,
			Fingerprint: request.Fingerprint,
			Decision:    contracts.ApprovalDeny,
			Reason:      "session canceled: " + context.Cause(ctx).Error(),
		}
		s.publish(contracts.EventStream{
			Kind:       contracts.EventApprovalResolved,
			Timestamp:  time.Now().UTC(),
			HITLCall:   &request,
			HITLResult: &decision,
		})
		return ctx.Err()
	}

	s.l.InfoContext(ctx, "tool approval resolved",
		"approval_id", request.ID,
		"decision", decision.Decision,
	)
	if decision.Decision != contracts.ApprovalApprove {
		if decision.Decision == contracts.ApprovalDeny && decision.Reason == userCanceledApprovalReason {
			return harnessErr.ErrTurnCanceled
		}

		if s.meta.AgentKind == contracts.ExperienceLoopAgent && s.stager != nil {
			s.stager.AddCorrection()
		}

		if call.Function.Name == contracts.LearnFromExperienceTool {
			s.recordLearningDenial(ctx, *call, decision.Reason)
		}

		if decision.Reason != "" {
			return fmt.Errorf("%w: %s", harnessErr.ErrApprovalDenied, decision.Reason)
		}
		return harnessErr.ErrApprovalDenied
	}
	*call = pending.request.ToolCall
	return nil
}
