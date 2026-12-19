package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/dipankardas011/infai/pkg/agent/contracts"
	harnessErr "github.com/dipankardas011/infai/pkg/agent/errors"
)

type genericOpenAICompatableAPI struct {
	b        contracts.ProvisionedModel
	endpoint *url.URL

	client *http.Client
	retry  retryPolicy
}

func NewOpenAICompatableAPI(b contracts.ProvisionedModel) (*genericOpenAICompatableAPI, error) {
	baseEndpoint, err := url.Parse(b.BaseEndpoint())
	if err != nil || !baseEndpoint.IsAbs() || baseEndpoint.Host == "" {
		return nil, fmt.Errorf("openai compatible api: invalid base endpoint %q", b.BaseEndpoint())
	}
	return &genericOpenAICompatableAPI{
		b:        b,
		endpoint: baseEndpoint.JoinPath("chat", "completions"),
		client:   newProviderHTTPClient(),
		retry:    defaultRetryPolicy,
	}, nil
}

type openAIChatRequest struct {
	Model           string               `json:"model"`
	Messages        []openAIWireMessage  `json:"messages"`
	MaxTokens       uint64               `json:"max_tokens,omitempty"`
	Temperature     *float64             `json:"temperature,omitempty"`
	ReasoningEffort string               `json:"reasoning_effort,omitempty"`
	Seed            *int                 `json:"seed,omitempty"`
	Stream          bool                 `json:"stream,omitempty"`
	StreamOptions   *openAIStreamOptions `json:"stream_options,omitempty"`
	Tools           []openAITool         `json:"tools,omitempty"`
}

// openAIWireMessage is the Chat Completions message shape. Content is a plain
// string for text-only turns and a content-part array when images are present.
type openAIWireMessage struct {
	Role             string               `json:"role"`
	Content          any                  `json:"content,omitempty"`
	ReasoningContent string               `json:"reasoning_content,omitempty"`
	Name             *string              `json:"name,omitempty"`
	ToolCallID       string               `json:"tool_call_id,omitempty"`
	ToolCalls        []contracts.ToolCall `json:"tool_calls,omitempty"`
}

// openAIWireMessages converts canonical messages into Chat Completions wire
// messages, dropping harness-only fields and translating image attachments.
func openAIWireMessages(model contracts.LLMModelConfiguration, messages []contracts.ChatMessage) []openAIWireMessage {
	wire := make([]openAIWireMessage, 0, len(messages))
	for _, message := range messages {
		wm := openAIWireMessage{
			Role:             message.Role,
			ReasoningContent: message.ReasoningContent,
			Name:             message.Name,
			ToolCallID:       message.ToolCallID,
			ToolCalls:        message.ToolCalls,
		}
		if message.Role != "tool" {
			if parts := chatCompletionsContent(message); parts != nil {
				wm.Content = parts
			} else if message.Content != nil {
				wm.Content = *message.Content
			}
			wire = append(wire, wm)
			continue
		}
		if message.Content != nil {
			wm.Content = *message.Content
		}
		wire = append(wire, wm)
		if len(message.Images) > 0 && model.SupportsInputModality(contracts.ModalityImage) {
			caption := "Image returned by the previous tool result."
			wire = append(wire, openAIWireMessage{
				Role:    "user",
				Content: chatCompletionsContent(contracts.ChatMessage{Content: &caption, Images: message.Images}),
			})
		}
	}
	return wire
}

type openAITool struct {
	Type     string         `json:"type"`
	Function contracts.Tool `json:"function"`
}

type openAIStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message contracts.ChatMessage `json:"message"`
	} `json:"choices"`
	Usage *contracts.TokenUsage `json:"usage"`
}

func (o *genericOpenAICompatableAPI) GetModelSpecs() contracts.ProvisionedModel { return o.b }

func (o *genericOpenAICompatableAPI) Generate(ctx context.Context, messages []contracts.ChatMessage, tools []contracts.Tool, opts *contracts.GenerateOptions) (contracts.ChatMessage, *contracts.TokenUsage, error) {
	messages, err := withHarnessBlocks(messages)
	if err != nil {
		return contracts.ChatMessage{}, nil, err
	}
	raw, err := o.buildRequest(messages, tools, opts)
	if err != nil {
		return contracts.ChatMessage{}, nil, err
	}

	resp, err := o.sendChatRequest(ctx, raw, opts)
	if err != nil {
		return contracts.ChatMessage{}, nil, err
	}
	defer resp.Body.Close()

	if opts != nil && opts.Stream {
		return o.readStream(ctx, resp.Body, opts)
	}

	var parsed openAIChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return contracts.ChatMessage{}, nil, err
	}
	if len(parsed.Choices) == 0 {
		return contracts.ChatMessage{}, nil, fmt.Errorf("openai compatible api: empty choices")
	}

	reply := parsed.Choices[0].Message
	if reply.Role == "" {
		reply.Role = "assistant"
	}

	return reply, parsed.Usage, nil
}

// buildRequest assembles the Chat Completions request body. It is separated
// from Generate so the exact wire payload can be asserted in tests.
func (o *genericOpenAICompatableAPI) buildRequest(messages []contracts.ChatMessage, tools []contracts.Tool, opts *contracts.GenerateOptions) ([]byte, error) {
	reqBody := openAIChatRequest{
		Model:       o.b.Model().Id,
		Messages:    openAIWireMessages(o.b.Model(), messages),
		MaxTokens:   o.b.Model().MaxOutputTokens,
		Temperature: o.b.Model().DefaultTemperature,
	}
	if o.b.ThinkingPattern() != "" {
		if value, ok := o.b.ThinkingLevelValue(); ok {
			reqBody.ReasoningEffort = value
		}
	}
	for _, tool := range tools {
		reqBody.Tools = append(reqBody.Tools, openAITool{
			Type:     "function",
			Function: tool,
		})
	}
	if opts != nil {
		if opts.Stream {
			reqBody.Stream = true
			reqBody.StreamOptions = &openAIStreamOptions{IncludeUsage: true}
		}
		reqBody.Seed = opts.Seed
	}
	return json.Marshal(reqBody)
}

// sendChatRequest performs the Chat Completions call under the adapter's retry
// policy. It returns as soon as the response headers arrive, so retries never
// run after a stream has started.
func (o *genericOpenAICompatableAPI) sendChatRequest(ctx context.Context, body []byte, opts *contracts.GenerateOptions) (*http.Response, error) {
	return o.retry.send(ctx, "openai compatible api", o.client, opts, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint.String(), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		auth := o.b.Auth()
		switch auth.Method {
		case contracts.NoneAuth:
		case contracts.APIKey:
			if strings.TrimSpace(auth.BearerToken) == "" {
				return nil, errors.New("openai compatible api: API key is required")
			}
			req.Header.Set("Authorization", "Bearer "+auth.BearerToken)
		default:
			return nil, fmt.Errorf("openai compatible api: unsupported auth method %q", auth.Method)
		}
		return req, nil
	})
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *contracts.TokenUsage `json:"usage"`
}

// readStream consumes an OpenAI-compatible SSE chat completion stream,
// delivering text deltas (content and reasoning, in stream order) to
// opts.OnDelta and accumulating the full message and usage. It uses a
// W3C-compliant SSE decoder so multi-line data, comments, and CRLF all work
// across modern providers.
func (o *genericOpenAICompatableAPI) readStream(ctx context.Context, body io.Reader, opts *contracts.GenerateOptions) (contracts.ChatMessage, *contracts.TokenUsage, error) {
	dec := NewDecoder(body)

	var content, reasoning strings.Builder
	var usage *contracts.TokenUsage
	var toolCalls []contracts.ToolCall

	for {
		if err := ctx.Err(); err != nil {
			return contracts.ChatMessage{}, nil, err
		}

		ev, err := dec.Decode()
		if err == io.EOF {
			break
		}
		if err != nil {
			return contracts.ChatMessage{}, nil, err
		}
		if ev.Data == "[DONE]" {
			break
		}

		var chunk openAIStreamChunk
		if err := json.Unmarshal([]byte(ev.Data), &chunk); err != nil {
			return contracts.ChatMessage{}, nil, err
		}
		if len(chunk.Choices) > 0 {
			d := chunk.Choices[0].Delta
			if d.Content != "" {
				content.WriteString(d.Content)
				if opts.OnDelta != nil && opts.OnDelta(contracts.DeltaContent, d.Content) {
					return contracts.ChatMessage{}, usage, harnessErr.ErrTurnCanceled
				}
			}
			if d.ReasoningContent != "" {
				reasoning.WriteString(d.ReasoningContent)
				if opts.OnDelta != nil && opts.OnDelta(contracts.DeltaReasoning, d.ReasoningContent) {
					return contracts.ChatMessage{}, usage, harnessErr.ErrTurnCanceled
				}
			}
			for _, delta := range d.ToolCalls {
				if delta.Index < 0 {
					return contracts.ChatMessage{}, nil, fmt.Errorf("openai compatible api: invalid tool call index %d", delta.Index)
				}
				for len(toolCalls) <= delta.Index {
					toolCalls = append(toolCalls, contracts.ToolCall{})
				}
				call := &toolCalls[delta.Index]
				if call.ID == "" {
					call.ID = delta.ID
				}
				if call.Type == "" {
					call.Type = delta.Type
				}
				call.Function.Name += contracts.ToolType(delta.Function.Name)
				call.Function.Arguments += delta.Function.Arguments
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}

	text := content.String()
	msg := contracts.ChatMessage{
		Role:             "assistant",
		Content:          &text,
		ReasoningContent: reasoning.String(),
	}
	for _, call := range toolCalls {
		if call.ID != "" || call.Function.Name != "" || call.Function.Arguments != "" {
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
	}
	return msg, usage, nil
}
