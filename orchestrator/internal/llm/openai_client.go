package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// OpenAIChatConfig configures an OpenAI-compatible Eino chat model shared by
// both the conductor chat path and the Eino agent backend.
type OpenAIChatConfig struct {
	BaseURL     string
	Model       string
	APIKey      string
	Timeout     time.Duration
	NumCtx      int
	MaxTokens   *int
	Temperature *float32
	Reasoning   bool
}

// providerTransport adds provider-required headers (e.g. OpenRouter
// attribution) and strips the placeholder Authorization header for local
// Ollama-compatible servers that expect no bearer token.
type providerTransport struct {
	base     http.RoundTripper
	headers  map[string]string
	omitAuth bool
}

func (t providerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if t.omitAuth {
		clone.Header.Del("Authorization")
	}
	for name, value := range t.headers {
		clone.Header.Set(name, value)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

// NewOpenAIChatModel builds a single eino-ext OpenAI-compatible ChatModel used
// by both conductor chat and the Eino agent runtime.
func NewOpenAIChatModel(ctx context.Context, cfg OpenAIChatConfig) (*openai.ChatModel, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	baseURL := strings.TrimSuffix(cfg.BaseURL, "/")
	apiKey := cfg.APIKey
	omitAuth := apiKey == "" || apiKey == ollamaKey
	if apiKey == "" {
		apiKey = ollamaKey
	}

	provider := DetectProvider(baseURL, cfg.APIKey)
	transport := providerTransport{
		headers:  provider.Headers(),
		omitAuth: omitAuth,
	}

	einoCfg := &openai.ChatModelConfig{
		APIKey:      apiKey,
		Model:       cfg.Model,
		BaseURL:     baseURL,
		ByAzure:     false,
		Timeout:     timeout,
		HTTPClient:  &http.Client{Timeout: timeout, Transport: transport},
		Temperature: cfg.Temperature,
		MaxTokens:   cfg.MaxTokens,
	}

	extra := map[string]any{}
	if cfg.NumCtx > 0 && provider == ProviderOllama {
		extra["options"] = map[string]any{"num_ctx": cfg.NumCtx}
	}
	if cfg.Reasoning {
		extra["reasoning_effort"] = "high"
	}
	for k, v := range provider.BodyFields() {
		extra[k] = v
	}
	if len(extra) > 0 {
		einoCfg.ExtraFields = extra
	}

	cm, err := openai.NewChatModel(ctx, einoCfg)
	if err != nil {
		return nil, apperr.Wrap(apperr.ModelRequestInvalid, err, "openai chat: construct model")
	}
	return cm, nil
}

// OpenAIClient speaks an OpenAI-compatible /v1/chat/completions endpoint via
// eino-ext's OpenAI ChatModel — OpenRouter, LM Studio, vLLM, llama.cpp server,
// or Ollama's own OpenAI-compat surface. Used by both conductor.Engine and
// eino's plain chat calls.
type OpenAIClient struct {
	baseURL   string
	model     string
	apiKey    string
	numCtx    int
	maxTokens int
	timeout   time.Duration
}

// NewOpenAIClient builds a client against baseURL, which must include any
// path prefix the target server needs (e.g. "https://openrouter.ai/api/v1").
func NewOpenAIClient(baseURL, model, apiKey string, numCtx int, timeout time.Duration) *OpenAIClient {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	return &OpenAIClient{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		numCtx:  numCtx,
		timeout: timeout,
	}
}

// WithMaxTokens returns a shallow copy of the client with an explicit
// max_tokens cap (<= 0 omits the field).
func (c *OpenAIClient) WithMaxTokens(maxTokens int) *OpenAIClient {
	if c == nil {
		return nil
	}
	cp := *c
	cp.maxTokens = maxTokens
	return &cp
}

// Model returns the configured model tag.
func (c *OpenAIClient) Model() string {
	if c == nil {
		return ""
	}
	return c.model
}

// ChatModel returns an Eino ToolCallingChatModel configured identically to this
// client, for callers that use native tool calling (e.g. conductor.Engine).
func (c *OpenAIClient) ChatModel(ctx context.Context) (model.ToolCallingChatModel, error) {
	if c == nil {
		return nil, apperr.New(apperr.ModelNotConfigured, "openai-compatible client not configured")
	}
	var maxTokens *int
	if c.maxTokens > 0 {
		v := c.maxTokens
		maxTokens = &v
	}
	return NewOpenAIChatModel(ctx, OpenAIChatConfig{
		BaseURL:   c.baseURL,
		Model:     c.model,
		APIKey:    c.apiKey,
		Timeout:   c.timeout,
		NumCtx:    c.numCtx,
		MaxTokens: maxTokens,
	})
}

func toSchemaMessages(system string, history []Message) []*schema.Message {
	msgs := make([]*schema.Message, 0, len(history)+1)
	msgs = append(msgs, schema.SystemMessage(system))
	for _, m := range history {
		switch m.Role {
		case "assistant":
			msgs = append(msgs, schema.AssistantMessage(m.Content, nil))
		case "system":
			msgs = append(msgs, schema.SystemMessage(m.Content))
		default:
			msgs = append(msgs, schema.UserMessage(m.Content))
		}
	}
	return msgs
}

func mapOpenAIError(err error) error {
	if err == nil {
		return nil
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "empty choices"):
		return apperr.Wrap(apperr.ModelReplyInvalid, err, "openai chat")
	case strings.Contains(lower, "status code:"):
		return apperr.Wrap(apperr.ModelRejected, err, "openai chat")
	default:
		return apperr.Wrap(apperr.ModelUnreachable, err, "openai chat")
	}
}

func reportEinoUsage(ctx context.Context, meta *schema.ResponseMeta) {
	if meta == nil || meta.Usage == nil {
		return
	}
	reportUsage(ctx, meta.Usage.PromptTokens, meta.Usage.CompletionTokens)
}

// Chat implements conductor.ChatBackend and agent.LLM.
func (c *OpenAIClient) Chat(ctx context.Context, system, user string) (string, error) {
	cm, err := c.ChatModel(ctx)
	if err != nil {
		return "", err
	}
	out, err := cm.Generate(ctx, toSchemaMessages(system, []Message{{Role: "user", Content: user}}))
	if err != nil {
		return "", mapOpenAIError(err)
	}
	if out == nil {
		return "", apperr.New(apperr.ModelReplyInvalid, "openai chat: empty response")
	}
	reportEinoUsage(ctx, out.ResponseMeta)
	return out.Content, nil
}

// ChatStream implements conductor.ChatBackend.
func (c *OpenAIClient) ChatStream(ctx context.Context, system, user string, onChunk func(chunk string)) (string, error) {
	return c.ChatHistoryStream(ctx, system, []Message{{Role: "user", Content: user}}, onChunk)
}

// ChatHistoryStream implements conductor.ChatBackend.
func (c *OpenAIClient) ChatHistoryStream(ctx context.Context, system string, history []Message, onChunk func(chunk string)) (string, error) {
	cm, err := c.ChatModel(ctx)
	if err != nil {
		return "", err
	}
	sr, err := cm.Stream(ctx, toSchemaMessages(system, history))
	if err != nil {
		return "", mapOpenAIError(err)
	}
	defer sr.Close()

	var full strings.Builder
	for {
		chunk, recvErr := sr.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			return "", mapOpenAIError(recvErr)
		}
		if chunk == nil {
			continue
		}
		reportEinoUsage(ctx, chunk.ResponseMeta)
		if chunk.Content != "" {
			full.WriteString(chunk.Content)
			if onChunk != nil {
				onChunk(chunk.Content)
			}
		}
	}
	if strings.TrimSpace(full.String()) == "" {
		return "", apperr.New(apperr.ModelReplyInvalid, "openai chat: empty streamed response")
	}
	return full.String(), nil
}
