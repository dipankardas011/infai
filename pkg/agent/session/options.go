package session

import (
	"errors"

	"github.com/dipankardas011/infai/pkg/agent/auditor"
	"github.com/dipankardas011/infai/pkg/agent/browser"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/memory"
	"github.com/dipankardas011/infai/pkg/agent/prompts"
	"github.com/google/uuid"
)

// SessionOption sets something only some sessions have. NewSession checks
// the options against the session's agent kind.
type SessionOption func(*sessionOptions)

type sessionOptions struct {
	parentID       uuid.UUID
	hitlPolicy     *auditor.HITLPolicy
	mcpServers     map[string]contracts.MCPServerConfig
	browser        *browser.Session
	memoryContext  prompts.MemoryContext
	sidecarLoop    *sidecarLoop
	experienceLoop *experienceLoop
}

// experienceLoop is the learning job an experience_loop session runs.
type experienceLoop struct {
	job      contracts.LearningJob
	maxTurns uint64
	stager   *memory.Stager
}

// sidecarLoop is the task a sidecar_loop session is created for.
type sidecarLoop struct {
	task             string
	acceptanceScript string
	maxTurns         uint64
}

func collectSessionOptions(opts []SessionOption) sessionOptions {
	var collected sessionOptions
	for _, apply := range opts {
		apply(&collected)
	}
	return collected
}

// WithParent makes the session a child of parentID.
func WithParent(parentID uuid.UUID) SessionOption {
	return func(options *sessionOptions) { options.parentID = parentID }
}

// WithHITLPolicy runs the session under policy instead of the built-in default,
// as a sidecar runs under its parent's.
func WithHITLPolicy(policy *auditor.HITLPolicy) SessionOption {
	return func(options *sessionOptions) { options.hitlPolicy = policy }
}

func hitlPolicyFor(kind contracts.AgentKind, mode contracts.LearningMode, options sessionOptions) (*auditor.HITLPolicy, error) {
	if kind == contracts.ExperienceLoopAgent {
		if options.hitlPolicy != nil {
			return nil, errors.New("experience_loop sessions keep their built-in policy")
		}
		if mode == contracts.SelfLearning {
			return auditor.SelfLearningPolicy(), nil
		}
		return auditor.GuidedLearningPolicy(), nil
	}
	if options.hitlPolicy != nil {
		return options.hitlPolicy, nil
	}
	return auditor.NewDefaultHITLPolicy(), nil
}

func WithMCPServers(servers map[string]contracts.MCPServerConfig) SessionOption {
	return func(options *sessionOptions) { options.mcpServers = servers }
}

func WithBrowser(browserSession *browser.Session) SessionOption {
	return func(options *sessionOptions) { options.browser = browserSession }
}

// WithMemoryContext puts the user's persona and the project's brief in the
// system prompt.
func WithMemoryContext(memoryContext prompts.MemoryContext) SessionOption {
	return func(options *sessionOptions) { options.memoryContext = memoryContext }
}

// WithSidecarLoop is what a sidecar_loop session works on: the task, its first
// message; the acceptance script that must pass for the task to count as done;
// and its turn limit.
func WithSidecarLoop(task, acceptanceScript string, maxTurns uint64) SessionOption {
	return func(options *sessionOptions) {
		options.sidecarLoop = &sidecarLoop{task: task, acceptanceScript: acceptanceScript, maxTurns: maxTurns}
	}
}

// WithExperienceLoop is what an experience_loop session works on: its first
// message and its turn limit.
func WithExperienceLoop(job contracts.LearningJob, maxTurns uint64) SessionOption {
	return func(options *sessionOptions) {
		options.experienceLoop = &experienceLoop{job: job, maxTurns: maxTurns}
	}
}
