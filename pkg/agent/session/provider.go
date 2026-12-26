package session

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/models"
	"github.com/google/uuid"
)

func (s *InfaiAgentSession) CurrentSessionModelContextWindow() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.model.GetModelSpecs().Model().MaxContextLength
}

func (s *InfaiAgentSession) AvailableThinkingPatterns() []contracts.InfaiThinkingLevel {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.model.GetModelSpecs().Model().AvailableThinkingPatterns()
}

// SupportedInputModalities returns the input modalities declared by the session's
// currently selected model.
func (s *InfaiAgentSession) SupportedInputModalities() []contracts.LLMSupportedModality {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]contracts.LLMSupportedModality(nil), s.model.GetModelSpecs().Model().InputModality...)
}

// SupportedOutputModalities returns the output modalities declared by the
// session's currently selected model.
func (s *InfaiAgentSession) SupportedOutputModalities() []contracts.LLMSupportedModality {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]contracts.LLMSupportedModality(nil), s.model.GetModelSpecs().Model().OutputModality...)
}

func (s *InfaiAgentSession) CurrentThinkingPattern() contracts.InfaiThinkingLevel {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.model.GetModelSpecs().ThinkingPattern()
}

// SetModel rebuilds the session's model adapter for the given provider and
// model and records the change in the session meta.
func (s *InfaiAgentSession) SetModel(choosenModel contracts.ProvisionedModel) error {
	model, err := models.ProvisionModelClient(choosenModel, s.meta.Cwd, s.meta.ID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	if s.meta.AgentKind == contracts.SidecarLoopAgent || s.meta.AgentKind == contracts.ExperienceLoopAgent {
		s.mu.Unlock()
		return errors.New(string(s.meta.AgentKind) + " sessions cannot change model")
	}
	if s.status != contracts.SessionIdle {
		s.mu.Unlock()
		return errors.New("session must be idle to change models")
	}
	s.model = model
	s.agent.SetModel(model)
	s.meta.Provider = model.GetModelSpecs().ProviderName()
	s.meta.Model = model.GetModelSpecs().Model().Id
	s.meta.UpdatedAt = time.Now().UTC()
	meta := s.meta
	s.mu.Unlock()
	if err := s.store.SaveMeta(meta); err != nil {
		s.l.Error("persist session metadata", "session_id", meta.ID, "error", err)
	}
	return nil
}

func (s *InfaiAgentSession) SetThinkingPattern(pattern contracts.InfaiThinkingLevel) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.meta.AgentKind == contracts.SidecarLoopAgent || s.meta.AgentKind == contracts.ExperienceLoopAgent {
		return errors.New(string(s.meta.AgentKind) + " sessions cannot change the thinking pattern")
	}
	if s.status != contracts.SessionIdle {
		return errors.New("session must be idle to change thinking")
	}

	provisioned, err := s.model.GetModelSpecs().WithThinkingPattern(pattern)
	if err != nil {
		return err
	}
	model, err := models.ProvisionModelClient(provisioned, s.meta.Cwd, s.meta.ID)
	if err != nil {
		return err
	}

	if s.status != contracts.SessionIdle {
		return errors.New("session became busy while changing thinking")
	}
	s.model = model
	s.agent.SetModel(model)
	return nil
}

func (s *InfaiAgentSession) SetProviderAuth(providerName string, auth contracts.LLMProviderAuth) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.status != contracts.SessionIdle {
		return errors.New("session must be idle to refresh provider authentication")
	}
	current := s.model.GetModelSpecs()
	if current.ProviderName() != providerName {
		return nil
	}

	provisioned := contracts.NewProvisionedModel(
		current.ProviderSlug(), current.ProviderName(), current.BaseEndpoint(), current.APIType(), auth, current.Model(),
	)
	var err error
	if current.ThinkingPattern() != "" {
		provisioned, err = provisioned.WithThinkingPattern(current.ThinkingPattern())
		if err != nil {
			return err
		}
	}
	model, err := models.ProvisionModelClient(provisioned, s.meta.Cwd, s.meta.ID)
	if err != nil {
		return err
	}

	if s.status != contracts.SessionIdle {
		return errors.New("session became busy while refreshing provider authentication")
	}
	s.model = model
	s.agent.SetModel(model)

	return nil
}

func (s *InfaiAgentSession) ProviderAuthNeedsRefresh(now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	specs := s.model.GetModelSpecs()
	switch specs.ProviderSlug() {
	case contracts.Codex:
		auth := specs.Auth()
		if auth.Method != contracts.OAuth2 {
			return false, errors.New("openai codex auth: OAuth credentials are missing; run provider login again")
		}
		if auth.ExpiresAt == nil {
			return false, errors.New("openai codex auth: token expiry is missing; run provider login again")
		}
		if auth.ExpiresAt.After(now.Add(5 * time.Minute)) {
			if auth.AccessToken == "" || auth.AccountID == "" {
				return false, errors.New("openai codex auth: credentials are incomplete; run provider login again")
			}
			return false, nil
		}
		if auth.RefreshToken == "" {
			return false, errors.New("openai codex auth: refresh token is missing; run provider login again")
		}
		return true, nil

	default:
		return false, nil
	}
}

// snapshotProviderState captures the model adaptor's resume state into the
// session metadata. The caller must hold s.mu.
func (s *InfaiAgentSession) snapshotProviderState() {
	if exporter, ok := s.model.(contracts.ClaudeCLIStateExporter); ok {
		s.meta.ClaudeCLIMeta = exporter.ExportCLIMeta()
	}
}

// sessionSeed derives a stable sampling seed from the session id, so every
// request in one session samples from the same stream and a resumed session
// reproduces it. The id is hashed rather than truncated: UUIDv7 and name-based
// ids put a timestamp or a hash prefix at the front, whose leading bytes alone
// would collide across sessions. Masking to 31 bits keeps the seed
// non-negative on every platform, since the provider takes a signed integer.
func sessionSeed(id uuid.UUID) int {
	sum := sha256.Sum256(id[:])
	return int(binary.BigEndian.Uint32(sum[:4]) & 0x7fffffff)
}
