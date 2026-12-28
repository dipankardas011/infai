package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"

	"github.com/dipankardas011/infai/pkg/agent/browser"
	"github.com/dipankardas011/infai/pkg/agent/contracts"
	"github.com/dipankardas011/infai/pkg/agent/glue"
	"github.com/dipankardas011/infai/pkg/agent/models"
	"github.com/dipankardas011/infai/pkg/agent/store"
	"github.com/google/uuid"
)

// ErrNoSession is returned by Chat when no session has been created/loaded
// yet.
var ErrNoSession = errors.New("client: no active session; create or load one first")

// ErrSessionNotOpen is returned by CloseSession when the server is not holding
// the session. Only a resident session has anything to close: a saved one is
// already closed.
var ErrSessionNotOpen = errors.New("session is not open in the engine")

// RemoteClient attaches the CLI to a running <binary> server. The REPL
// explicitly creates or loads a session and calls SetSession; Chat then reuses
// that session, so the conversation persists server-side.
type RemoteClient struct {
	baseURL   string
	client    *http.Client
	mu        sync.Mutex
	sessionID uuid.UUID
}

func NewRemoteClient(baseURL string) *RemoteClient {
	return &RemoteClient{
		baseURL: baseURL,
		client:  &http.Client{},
	}
}

func (c *RemoteClient) SetSession(id uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionID = id
}

func (c *RemoteClient) SessionID() uuid.UUID {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionID
}

func (c *RemoteClient) SendMessage(ctx context.Context, input contracts.UserInput, thinking contracts.InfaiThinkingLevel) error {
	sessionID := c.SessionID()
	if sessionID == uuid.Nil {
		return ErrNoSession
	}
	payload := struct {
		ClientMessageID string                       `json:"client_message_id,omitempty"`
		Prompt          string                       `json:"prompt"`
		Images          []contracts.ImageInput       `json:"images,omitempty"`
		Thinking        contracts.InfaiThinkingLevel `json:"thinking"`
	}{ClientMessageID: input.ClientMessageID, Prompt: input.Text, Images: input.Images, Thinking: thinking}
	return c.postJSON(ctx, "/v1/sessions/"+sessionID.String()+"/chat", payload, http.StatusAccepted)
}

func (c *RemoteClient) JoinSession(ctx context.Context, id uuid.UUID, onView func(glue.SessionView), onEvent func(contracts.EventStream)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions/"+id.String()+"/join-stream", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readAPIError(resp)
	}

	decoder := models.NewDecoder(resp.Body)
	first := true
	for {
		event, err := decoder.Decode()
		if err == io.EOF && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if first {
			var view glue.SessionView
			if err := json.Unmarshal([]byte(event.Data), &view); err != nil {
				return err
			}
			first = false
			if onView != nil {
				onView(view)
			}
			continue
		}
		var live contracts.EventStream
		if err := json.Unmarshal([]byte(event.Data), &live); err != nil {
			return err
		}
		if onEvent != nil {
			onEvent(live)
		}
	}
}

func (c *RemoteClient) Chat(ctx context.Context, input contracts.UserInput, thinking contracts.InfaiThinkingLevel, onDelta func(kind contracts.EventStreamKind, text string), onApproval func(ApprovalUpdate)) (*ChatReply, error) {
	sessionID := c.SessionID()
	if sessionID == uuid.Nil {
		return nil, ErrNoSession
	}

	joinCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	views := make(chan glue.SessionView, 1)
	events := make(chan contracts.EventStream, 128)
	joinErr := make(chan error, 1)
	go func() {
		joinErr <- c.JoinSession(joinCtx, sessionID, func(view glue.SessionView) {
			views <- view
		}, func(event contracts.EventStream) {
			select {
			case events <- event:
			case <-joinCtx.Done():
			}
		})
	}()

	var view glue.SessionView
	select {
	case view = <-views:
	case err := <-joinErr:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := c.SendMessage(ctx, input, thinking); err != nil {
		return nil, err
	}

	reply := &ChatReply{SessionID: sessionID, Model: view.Meta.Model, Name: view.Meta.Name}
	sawRunning := false
	for {
		select {
		case event := <-events:
			content := ""
			if event.Content != nil {
				content = *event.Content
			}
			switch event.Kind {
			case contracts.EventSessionTransitionState:
				status := contracts.SessionStatus(content)
				if status == contracts.SessionBusy || status == contracts.SessionWaitingApproval || status == contracts.SessionCompacting {
					sawRunning = true
				}
				if status == contracts.SessionIdle && sawRunning {
					reply.Status = string(status)
					return reply, nil
				}
			case contracts.EventSessionFatal:
				return nil, errors.New(content)
			case contracts.EventApprovalRequested:
				if onApproval != nil && event.HITLCall != nil {
					onApproval(ApprovalUpdate{Type: string(event.Kind), Approval: approvalFromRequest(event.HITLCall)})
				}
			case contracts.EventApprovalResolved:
				if onApproval != nil {
					onApproval(ApprovalUpdate{Type: string(event.Kind)})
				}
			case contracts.NotifyAgentUsage:
				var usage contracts.TokenUsage
				if json.Unmarshal([]byte(content), &usage) == nil {
					reply.Usage = &usage
					reply.ContextTokens = usage.ContextWindowTokens()
				}
			case contracts.EventCompactionExecuted:
				if onDelta == nil || event.Compaction == nil {
					break
				}
				if event.Compaction.Err != "" {
					// The manual path is reported by the /compact result.
					if event.Compaction.Automatic {
						onDelta(event.Kind, "compaction failed: "+event.Compaction.Err)
					}
					break
				}
				if event.Compaction.Summary != "" {
					onDelta(event.Kind, event.Compaction.Summary)
				}
			case contracts.DeltaContent:
				reply.Reply += content
				if onDelta != nil && content != "" {
					onDelta(event.Kind, content)
				}
			case contracts.DeltaReasoning:
				reply.ReasoningContent += content
				if onDelta != nil && content != "" {
					onDelta(event.Kind, content)
				}
			default:
				// Only content-bearing events arrive here. Tool calls, tool
				// results, skill loads and compaction write structured fields
				// instead, so they never reach this callback: a client that
				// wants them reads the fields, not this stream.
				if onDelta != nil && content != "" {
					onDelta(event.Kind, content)
				}
			}
		case err := <-joinErr:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func approvalFromRequest(request *contracts.ApprovalRequest) *Approval {
	if request == nil {
		return nil
	}
	toolCall := request.ToolCall
	return &Approval{
		ID:          request.ID,
		SessionID:   request.SessionID,
		Fingerprint: request.Fingerprint,
		ToolCall:    &toolCall,
		ExpiresAt:   request.ExpiresAt,
	}
}

func (c *RemoteClient) CancelTurn(ctx context.Context, id uuid.UUID) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/sessions/"+id.String()+"/cancel", nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("server: status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *RemoteClient) ResolveApproval(ctx context.Context, approval Approval, conclusion contracts.ApprovalConclusion) error {
	conclusion.ReqID, conclusion.Fingerprint = approval.ID, approval.Fingerprint
	payload, err := json.Marshal(conclusion)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/v1/sessions/"+approval.SessionID.String()+"/approvals/"+approval.ID.String(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("server: status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *RemoteClient) ResolveElicitation(ctx context.Context, id uuid.UUID, reqID uuid.UUID, action string, content map[string]any) error {
	return c.postJSON(ctx,
		"/v1/sessions/"+id.String()+"/elicitations/"+reqID.String(),
		glue.ResolveElicitationRequest{Action: action, Content: content},
		http.StatusAccepted)
}

// ---- providers ----

func (c *RemoteClient) ListAllProviderModels(ctx context.Context) ([]glue.ListModelOutput, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var out []glue.ListModelOutput
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *RemoteClient) ProviderAuthMethods(ctx context.Context, providerID contracts.ProviderSlug) ([]contracts.ProviderAuthMethod, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/providers/"+string(providerID)+"/auth-methods", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var methods []contracts.ProviderAuthMethod
	if err := json.NewDecoder(resp.Body).Decode(&methods); err != nil {
		return nil, err
	}
	return methods, nil
}

func (c *RemoteClient) LoginProvider(ctx context.Context, input glue.LoginProviderInput, onUpdate func(glue.LoginProviderOutput)) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/providers/login", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readAPIError(resp)
	}

	dec := models.NewDecoder(resp.Body)
	for {
		event, err := dec.Decode()
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		var output glue.LoginProviderOutput
		if err := json.Unmarshal([]byte(event.Data), &output); err != nil {
			return err
		}
		if onUpdate != nil {
			onUpdate(output)
		}
		switch output.Status {
		case contracts.ProviderAuthComplete:
			return nil
		case contracts.ProviderAuthFailed:
			if output.Error == "" {
				output.Error = "authentication failed"
			}
			return errors.New(output.Error)
		case contracts.ProviderAuthPending:
		default:
			return fmt.Errorf("provider authentication returned unknown status %q", output.Status)
		}
	}
}

func (c *RemoteClient) LogoutProvider(ctx context.Context, providerID contracts.ProviderSlug) error {
	return c.providerAction(ctx, "/v1/providers/logout", glue.LogoutProviderInput{ProviderID: providerID})
}

func (c *RemoteClient) providerAction(ctx context.Context, path string, input any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return readAPIError(resp)
	}
	return nil
}

// ---- sessions ----

func (c *RemoteClient) CreateSession(ctx context.Context, opts SessionCreateOptions) (*glue.SessionOutput, error) {
	var out glue.SessionOutput
	err := c.postJSONInto(ctx, "/v1/sessions", opts, http.StatusCreated, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *RemoteClient) LoadSession(ctx context.Context, id uuid.UUID) (*glue.SessionOutput, error) {
	var out glue.SessionOutput
	err := c.postJSONInto(ctx, "/v1/sessions/"+id.String()+"/load", struct{}{}, http.StatusOK, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSessionIdentities names the sessions the ids belong to. An id that names
// nothing is left out of the answer.
func (c *RemoteClient) GetSessionIdentities(ctx context.Context, ids []uuid.UUID) ([]contracts.SessionIdentity, error) {
	query := url.Values{}
	for _, id := range ids {
		query.Add("ids", id.String())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions/identities?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var out []contracts.SessionIdentity
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *RemoteClient) GetSessionIdentity(ctx context.Context, id uuid.UUID) (string, contracts.AgentKind, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions/"+id.String()+"/identity", nil)
	if err != nil {
		return "", "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", readAPIError(resp)
	}
	var out glue.SessionIdentityResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", err
	}
	return out.Name, out.AgentKind, nil
}

// GetSession fetches a session's meta and active timeline records so a resumed
// session can render its history.
func (c *RemoteClient) GetSession(ctx context.Context, id uuid.UUID) (*store.SessionMeta, []store.Record, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions/"+id.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, readAPIError(resp)
	}
	var out struct {
		Meta    store.SessionMeta `json:"meta"`
		Records []store.Record    `json:"records"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, nil, err
	}
	return &out.Meta, out.Records, nil
}

func (c *RemoteClient) GetTimeline(ctx context.Context, id uuid.UUID) (*TimelineView, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions/"+id.String()+"/timeline", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var out TimelineView
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetReport fetches the session's entire timeline as one self-contained HTML page.
func (c *RemoteClient) GetReport(ctx context.Context, id uuid.UUID) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions/"+id.String()+"/report", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	return io.ReadAll(resp.Body)
}

func (c *RemoteClient) SelectBranch(ctx context.Context, id, eventID uuid.UUID) (contracts.TaskChecklistState, error) {
	var response struct {
		TaskChecklist contracts.TaskChecklistState `json:"task_checklist"`
	}
	err := c.postJSONInto(ctx, "/v1/sessions/"+id.String()+"/timeline/branch", map[string]uuid.UUID{"event_id": eventID}, http.StatusOK, &response)
	return response.TaskChecklist, err
}

func (c *RemoteClient) DeleteSession(ctx context.Context, id uuid.UUID) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/v1/sessions/"+id.String(), nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return readAPIError(resp)
	}
	return nil
}

// CloseSession tears down the agent the server is holding for a session. The
// session stays on disk and can be opened again; only its runtime state goes.
func (c *RemoteClient) CloseSession(ctx context.Context, id uuid.UUID) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/sessions/"+id.String()+"/close", nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrSessionNotOpen
	}
	if resp.StatusCode != http.StatusNoContent {
		return readAPIError(resp)
	}
	return nil
}

func (c *RemoteClient) RenameSession(ctx context.Context, id uuid.UUID, name string) (*store.SessionMeta, error) {
	var meta store.SessionMeta
	err := c.postJSONInto(ctx, "/v1/sessions/"+id.String()+"/rename", map[string]string{"name": name}, http.StatusOK, &meta)
	if err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *RemoteClient) HasPersona(ctx context.Context) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/persona", nil)
	if err != nil {
		return false, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, readAPIError(resp)
}

func (c *RemoteClient) SetPersona(ctx context.Context, text string) error {
	return c.postJSONInto(ctx, "/v1/persona", glue.Persona{Text: text}, http.StatusNoContent, nil)
}

func (c *RemoteClient) ListProjects(ctx context.Context) ([]store.Project, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/projects", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var out []store.Project
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *RemoteClient) ListSessions(ctx context.Context) ([]contracts.SessionSummary, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/sessions", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var out []contracts.SessionSummary
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *RemoteClient) SetSessionModel(ctx context.Context, provider, model string) (*glue.SessionOutput, error) {
	var out glue.SessionOutput
	err := c.postJSONInto(ctx, "/v1/sessions/"+c.SessionID().String()+"/model", map[string]string{"provider": provider, "model": model}, http.StatusOK, &out)
	return &out, err
}

func (c *RemoteClient) ListHITLPolicies(ctx context.Context) (glue.HITLPoliciesOutput, error) {
	var output glue.HITLPoliciesOutput
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/policies", nil)
	if err != nil {
		return output, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return output, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return output, readAPIError(resp)
	}
	err = json.NewDecoder(resp.Body).Decode(&output)
	return output, err
}

func (c *RemoteClient) CreateHITLPolicy(ctx context.Context, name string, decisions contracts.HITLPolicyConfig) error {
	var output glue.HITLPoliciesOutput
	return c.postJSONInto(ctx, "/v1/policies", glue.CreateHITLPolicyRequest{Name: name, Policy: decisions}, http.StatusCreated, &output)
}

func (c *RemoteClient) RemoveHITLPolicy(ctx context.Context, name string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/v1/policies/"+url.PathEscape(name), nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readAPIError(resp)
	}
	return nil
}

func (c *RemoteClient) SetSessionPolicy(ctx context.Context, policy string) (*glue.SessionOutput, error) {
	id := c.SessionID()
	if id == uuid.Nil {
		return nil, ErrNoSession
	}
	var out glue.SessionOutput
	err := c.postJSONInto(ctx, "/v1/sessions/"+id.String()+"/policy", glue.SetHITLPolicyRequest{Policy: policy}, http.StatusOK, &out)
	return &out, err
}

func (c *RemoteClient) Compact(ctx context.Context) (*store.SessionMeta, error) {
	id := c.SessionID()
	if id == uuid.Nil {
		return nil, ErrNoSession
	}
	var meta store.SessionMeta
	if err := c.postJSONInto(ctx, "/v1/sessions/"+id.String()+"/compact", struct{}{}, http.StatusOK, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *RemoteClient) RenderMCPPrompt(ctx context.Context, id uuid.UUID, server, name string, arguments map[string]string) ([]contracts.ChatMessage, error) {
	var messages []contracts.ChatMessage
	err := c.postJSONInto(ctx, "/v1/sessions/"+id.String()+"/prompts", glue.RenderPromptRequest{Server: server, Name: name, Arguments: arguments}, http.StatusOK, &messages)
	if err != nil {
		return nil, err
	}
	return messages, nil
}

func (c *RemoteClient) postJSON(ctx context.Context, path string, body any, wantCode int) error {
	var out any
	return c.postJSONInto(ctx, path, body, wantCode, &out)
}

func (c *RemoteClient) postJSONInto(ctx context.Context, path string, body any, wantCode int, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantCode {
		return readAPIError(resp)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func readAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != "" {
		return fmt.Errorf("server: %s", e.Error)
	}
	return fmt.Errorf("server: status %d: %s", resp.StatusCode, string(body))
}

func (c *RemoteClient) ListMCPServers(ctx context.Context) ([]glue.MCPServerView, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/mcp/servers", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readAPIError(resp)
	}
	var out []glue.MCPServerView
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *RemoteClient) AddMCPServer(ctx context.Context, input glue.MCPServerInput) (glue.MCPServerView, error) {
	var out glue.MCPServerView
	err := c.postJSONInto(ctx, "/v1/mcp/servers", input, http.StatusCreated, &out)
	return out, err
}

func (c *RemoteClient) EditMCPServer(ctx context.Context, input glue.MCPServerInput) (glue.MCPServerView, error) {
	var out glue.MCPServerView
	err := c.putJSONInto(ctx, "/v1/mcp/servers/"+input.Name, input, http.StatusOK, &out)
	return out, err
}

func (c *RemoteClient) RemoveMCPServer(ctx context.Context, name string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/v1/mcp/servers/"+name, nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return readAPIError(resp)
	}
	return nil
}

func (c *RemoteClient) ProbeMCPServer(ctx context.Context, name string) (glue.MCPProbeOutput, error) {
	var out glue.MCPProbeOutput
	err := c.postJSONInto(ctx, "/v1/mcp/servers/"+name+"/probe", struct{}{}, http.StatusOK, &out)
	return out, err
}

// LoginMCPServer runs one interactive authorization and reports its progress.
// The engine sends the authorization URL as a pending update and only then
// blocks, so the URL has to be shown as soon as it arrives.
func (c *RemoteClient) LoginMCPServer(ctx context.Context, name string, onUpdate func(glue.MCPLoginOutput)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/mcp/servers/"+name+"/login", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readAPIError(resp)
	}

	dec := models.NewDecoder(resp.Body)
	for {
		event, err := dec.Decode()
		if err == io.EOF {
			return io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		var output glue.MCPLoginOutput
		if err := json.Unmarshal([]byte(event.Data), &output); err != nil {
			return err
		}
		if onUpdate != nil {
			onUpdate(output)
		}
		switch output.Status {
		case contracts.ProviderAuthComplete:
			return nil
		case contracts.ProviderAuthFailed:
			if output.Error == "" {
				output.Error = "authorization failed"
			}
			return errors.New(output.Error)
		case contracts.ProviderAuthPending:
		default:
			return fmt.Errorf("MCP authorization returned unknown status %q", output.Status)
		}
	}
}

func (c *RemoteClient) putJSONInto(ctx context.Context, path string, body any, wantCode int, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantCode {
		return readAPIError(resp)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// ---- browser ----

// BaseURL is the daemon address this client talks to.
func (c *RemoteClient) BaseURL() string {
	return c.baseURL
}

func (c *RemoteClient) BrowserStatus(ctx context.Context) (browser.Status, error) {
	var output browser.Status
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/browser/status", nil)
	if err != nil {
		return output, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return output, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return output, readAPIError(resp)
	}
	err = json.NewDecoder(resp.Body).Decode(&output)
	return output, err
}
