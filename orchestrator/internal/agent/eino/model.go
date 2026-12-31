package eino

import (
	"context"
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
// transient-error retry resilience (429 / 502 / 503 / 504 / connection resets) so
// temporary provider blips do not abort a long pentest task.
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

// isRetryableModelError leaves out what the run recovers from itself, see run.recovery.
func isRetryableModelError(ctx context.Context, err error) bool {
	return ctx.Err() == nil && llm.IsTransient(err) && !llm.IsContextOverflow(err) && !isGarbledToolCall(err)
}
