package llm

import "context"

// Usage is what a model reported for one request.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type usageKey struct{}

// WithUsage makes a streamed chat call under ctx write what the model reports into
// usage. It stays zero when the provider reports nothing.
func WithUsage(ctx context.Context, usage *Usage) context.Context {
	return context.WithValue(ctx, usageKey{}, usage)
}

func reportUsage(ctx context.Context, input, output int) {
	if usage, ok := ctx.Value(usageKey{}).(*Usage); ok && (input > 0 || output > 0) {
		*usage = Usage{InputTokens: input, OutputTokens: output}
	}
}
