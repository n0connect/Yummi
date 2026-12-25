package eino

import (
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/llm"
)

// NewOpenAIChatClient delegates to the shared llm.OpenAIClient so both the
// conductor and Eino's plain chat calls share one implementation, one timeout
// contract, and one provider-header/body path.
func NewOpenAIChatClient(baseURL, model, apiKey string, numCtx, maxTokens int, timeout time.Duration) *llm.OpenAIClient {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	client := llm.NewOpenAIClient(baseURL, model, apiKey, numCtx, timeout)
	if mt := resolveMaxTokens(baseURL, maxTokens); mt != nil {
		client = client.WithMaxTokens(*mt)
	}
	return client
}
