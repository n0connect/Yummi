package llm

import "testing"

func TestDetectProvider(t *testing.T) {
	cases := []struct {
		baseURL, apiKey string
		want            Provider
		metered         bool
	}{
		{"http://localhost:11434/v1", "", ProviderOllama, false},
		{"http://localhost:11434/v1", "ollama", ProviderOllama, false},
		{"http://localhost:8000/v1", "vllm-key", ProviderCompatible, false},
		{"https://openrouter.ai/api/v1", "sk-or-1", ProviderOpenRouter, true},
		{"https://openrouter.ai/api/v1", "", ProviderOpenRouter, true},
		{"https://api.openai.com/v1", "sk-1", ProviderOpenAI, true},
		{"https://api.openai.com/v1", "ollama", ProviderOpenAI, true},
	}
	for _, tc := range cases {
		got := DetectProvider(tc.baseURL, tc.apiKey)
		if got != tc.want || got.Metered() != tc.metered {
			t.Errorf("DetectProvider(%q, %q) = %s (metered %v), want %s (metered %v)",
				tc.baseURL, tc.apiKey, got, got.Metered(), tc.want, tc.metered)
		}
		if named := got.Headers() != nil; named != (tc.want == ProviderOpenRouter) {
			t.Errorf("%s: attribution headers sent = %v", got, named)
		}
	}
}
