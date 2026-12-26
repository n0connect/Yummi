package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// OpenAIClient speaks an OpenAI-compatible /v1/chat/completions endpoint —
// OpenRouter, LM Studio, vLLM, llama.cpp server, or Ollama's own OpenAI-compat
// surface. Used by both conductor.Engine and eino's plain chat calls.
type OpenAIClient struct {
	baseURL   string
	model     string
	apiKey    string
	numCtx    int
	maxTokens int
	http      *http.Client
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
		http:    &http.Client{Timeout: timeout},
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

func (c *OpenAIClient) provider() Provider { return DetectProvider(c.baseURL, c.apiKey) }

func (c *OpenAIClient) newRequest(ctx context.Context, payload map[string]any) (*http.Request, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, apperr.Wrap(apperr.ModelRequestInvalid, err, "openai chat: encode request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, apperr.Wrap(apperr.ModelRequestInvalid, err, "openai chat: build request")
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" && c.apiKey != "ollama" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	for name, value := range c.provider().Headers() {
		req.Header.Set(name, value)
	}
	return req, nil
}

func (c *OpenAIClient) buildPayload(system string, history []Message, stream bool) map[string]any {
	msgs := make([]map[string]string, 0, len(history)+1)
	msgs = append(msgs, map[string]string{"role": "system", "content": system})
	for _, m := range history {
		msgs = append(msgs, map[string]string{"role": m.Role, "content": m.Content})
	}
	payload := map[string]any{
		"model":    c.model,
		"messages": msgs,
		"stream":   stream,
	}
	if stream {
		// Without it a stream ends without the token counts.
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	provider := c.provider()
	for k, v := range provider.BodyFields() {
		payload[k] = v
	}
	if c.numCtx > 0 && provider == ProviderOllama {
		payload["options"] = map[string]any{"num_ctx": c.numCtx}
	}
	if c.maxTokens > 0 {
		payload["max_tokens"] = c.maxTokens
	}
	return payload
}

func (c *OpenAIClient) post(ctx context.Context, system string, history []Message, stream bool) (*http.Response, error) {
	req, err := c.newRequest(ctx, c.buildPayload(system, history, stream))
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, apperr.Wrap(apperr.ModelUnreachable, err, "openai chat: request")
	}
	if resp.StatusCode != http.StatusOK {
		err := Rejection("openai chat:", resp)
		_ = resp.Body.Close()
		return nil, err
	}
	return resp, nil
}

// Chat implements conductor.ChatBackend and agent.LLM.
func (c *OpenAIClient) Chat(ctx context.Context, system, user string) (string, error) {
	if c == nil {
		return "", apperr.New(apperr.ModelNotConfigured, "openai-compatible client not configured")
	}
	resp, err := c.post(ctx, system, []Message{{Role: "user", Content: user}}, false)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", apperr.Wrap(apperr.ModelReplyInvalid, err, "openai chat: decode response")
	}
	if len(out.Choices) == 0 {
		return "", apperr.New(apperr.ModelReplyInvalid, "openai chat: empty choices")
	}
	return out.Choices[0].Message.Content, nil
}

// ChatStream implements conductor.ChatBackend.
func (c *OpenAIClient) ChatStream(ctx context.Context, system, user string, onChunk func(chunk string)) (string, error) {
	if c == nil {
		return "", apperr.New(apperr.ModelNotConfigured, "openai-compatible client not configured")
	}
	return c.chatHistoryStream(ctx, system, []Message{{Role: "user", Content: user}}, onChunk)
}

// ChatHistoryStream implements conductor.ChatBackend.
func (c *OpenAIClient) ChatHistoryStream(ctx context.Context, system string, history []Message, onChunk func(chunk string)) (string, error) {
	if c == nil {
		return "", apperr.New(apperr.ModelNotConfigured, "openai-compatible client not configured")
	}
	return c.chatHistoryStream(ctx, system, history, onChunk)
}

func (c *OpenAIClient) chatHistoryStream(ctx context.Context, system string, history []Message, onChunk func(chunk string)) (string, error) {
	resp, err := c.post(ctx, system, history, true)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	var full strings.Builder
	reader := bufio.NewReader(resp.Body)
	for {
		raw, readErr := reader.ReadBytes('\n')
		line := strings.TrimSpace(string(raw))
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				break
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
				Usage *struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal([]byte(data), &chunk); err == nil {
				if chunk.Error != nil {
					return "", apperr.Wrap(apperr.ModelReplyInvalid, errors.New(chunk.Error.Message), "openai chat")
				}
				if chunk.Usage != nil {
					reportUsage(ctx, chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens)
				}
				for _, ch := range chunk.Choices {
					if ch.Delta.Content == "" {
						continue
					}
					full.WriteString(ch.Delta.Content)
					if onChunk != nil {
						onChunk(ch.Delta.Content)
					}
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return "", apperr.Wrap(apperr.ModelUnreachable, readErr, "read stream")
		}
	}
	if strings.TrimSpace(full.String()) == "" {
		return "", apperr.New(apperr.ModelReplyInvalid, "openai chat: empty streamed response")
	}
	return full.String(), nil
}
