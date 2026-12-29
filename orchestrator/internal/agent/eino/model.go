package eino

import (
	"context"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/n0connect/yummi/orchestrator/internal/llm"
)

// defaultCloudMaxTokens caps a single ReAct turn's completion size against a
// metered cloud provider when the operator hasn't set an explicit override.
const defaultCloudMaxTokens = 8192

func resolveMaxTokens(baseURL string, explicit int) *int {
	if explicit > 0 {
		v := explicit
		return &v
	}
	if llm.DetectProvider(baseURL, "").Metered() {
		v := defaultCloudMaxTokens
		return &v
	}
	return nil
}

// NewOllamaChatModel builds an Eino ChatModel pointed at an OpenAI-compatible
// endpoint (Ollama, LM Studio, vLLM, OpenAI, or OpenRouter), wrapped with
// transient-error retry resilience (429 / 5xx / network resets) so temporary
// provider blips do not abort a long pentest task.
func NewOllamaChatModel(ctx context.Context, baseURL, modelName, apiKey string, timeout time.Duration, numCtx, maxTokens int, reasoning bool) (model.ToolCallingChatModel, error) {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	zeroTemp := float32(0)
	base, err := llm.NewOpenAIChatModel(ctx, llm.OpenAIChatConfig{
		BaseURL:     baseURL,
		Model:       modelName,
		APIKey:      apiKey,
		Timeout:     timeout,
		NumCtx:      numCtx,
		MaxTokens:   resolveMaxTokens(baseURL, maxTokens),
		Temperature: &zeroTemp,
		Reasoning:   reasoning,
	})
	if err != nil {
		return nil, err
	}
	return &resilientChatModel{inner: base, maxAttempts: 3, baseDelay: time.Second}, nil
}

type resilientChatModel struct {
	inner       model.ToolCallingChatModel
	maxAttempts int
	baseDelay   time.Duration
}

func (m *resilientChatModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	var lastErr error
	for attempt := 0; attempt < m.maxAttempts; attempt++ {
		msg, err := m.inner.Generate(ctx, input, opts...)
		if err == nil {
			return msg, nil
		}
		lastErr = err
		if !isRetryableModelError(ctx, err) || attempt+1 == m.maxAttempts {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(m.baseDelay * time.Duration(1<<attempt)):
		}
	}
	return nil, lastErr
}

func (m *resilientChatModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	var lastErr error
	for attempt := 0; attempt < m.maxAttempts; attempt++ {
		sr, err := m.inner.Stream(ctx, input, opts...)
		if err == nil {
			return sr, nil
		}
		lastErr = err
		if !isRetryableModelError(ctx, err) || attempt+1 == m.maxAttempts {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(m.baseDelay * time.Duration(1<<attempt)):
		}
	}
	return nil, lastErr
}

func (m *resilientChatModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	next, err := m.inner.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &resilientChatModel{inner: next, maxAttempts: m.maxAttempts, baseDelay: m.baseDelay}, nil
}

func isRetryableModelError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil || llm.IsContextOverflow(err) || isGarbledToolCall(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, transient := range []string{"429", "rate limit", "too many requests", "502", "503", "504", "bad gateway", "service unavailable", "connection reset"} {
		if strings.Contains(msg, transient) {
			return true
		}
	}
	return false
}
