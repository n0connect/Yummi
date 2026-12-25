package llm

import "strings"

// Provider is who answers at an OpenAI-compatible endpoint. What a request may
// contain, and whether it costs money, depends on it.
type Provider string

const (
	ProviderOllama     Provider = "ollama"
	ProviderOpenRouter Provider = "openrouter"
	ProviderOpenAI     Provider = "openai"
	// ProviderCompatible is any other server that asks for an API key.
	ProviderCompatible Provider = "openai-compatible"
)

// ollamaKey is the API key of a server that needs none: OpenAI clients insist on
// sending one.
const ollamaKey = "ollama"

// DetectProvider tells the provider from the address and the key.
func DetectProvider(baseURL, apiKey string) Provider {
	switch {
	case strings.Contains(baseURL, "openrouter.ai"):
		return ProviderOpenRouter
	case strings.Contains(baseURL, "api.openai.com"):
		return ProviderOpenAI
	case apiKey == "" || apiKey == ollamaKey:
		return ProviderOllama
	default:
		return ProviderCompatible
	}
}

// Metered reports whether the provider bills every token.
func (p Provider) Metered() bool { return p == ProviderOpenRouter || p == ProviderOpenAI }

// Headers are the request headers that name this program to the provider, nil
// when it does not ask for any.
func (p Provider) Headers() map[string]string {
	if p != ProviderOpenRouter {
		return nil
	}
	return map[string]string{
		"HTTP-Referer": "https://github.com/n0connect/yummi",
		"X-Title":      "Yummi Pentest Conductor",
	}
}

// BodyFields are the request fields only this provider knows. They switch off
// OpenRouter's own compression, which silently cuts the middle out of a long prompt:
// for an agent that is evidence, and Yummi manages its context itself.
func (p Provider) BodyFields() map[string]any {
	if p != ProviderOpenRouter {
		return nil
	}
	return map[string]any{
		"plugins": []map[string]any{{"id": "context-compression", "enabled": false}},
	}
}
