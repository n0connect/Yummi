package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIClientChat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("expected /chat/completions, got %s", r.URL.Path)
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Model != "test-model" {
			t.Errorf("expected model 'test-model', got %q", req.Model)
		}
		if req.Stream {
			t.Error("expected stream:false for Chat")
		}
		if len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Role != "user" {
			t.Fatalf("unexpected messages: %+v", req.Messages)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hello from openai-compat"}}]}`)
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "test-model", "test-key", 0, 0)
	resp, err := client.Chat(context.Background(), "system prompt", "user question")
	if err != nil {
		t.Fatalf("Chat failed: %v", err)
	}
	if resp != "hello from openai-compat" {
		t.Errorf("unexpected response: %q", resp)
	}
}

func TestOpenAIClientChatSendsAuthHeader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test-123" {
			t.Errorf("expected Authorization header, got %q", got)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "sk-test-123", 0, 0)
	if _, err := client.Chat(context.Background(), "s", "u"); err != nil {
		t.Fatalf("Chat failed: %v", err)
	}
}

func TestOpenAIClientOmitsAuthHeaderForOllamaPlaceholder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("expected no Authorization header for placeholder key, got %q", got)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "ollama", 0, 0)
	if _, err := client.Chat(context.Background(), "s", "u"); err != nil {
		t.Fatalf("Chat failed: %v", err)
	}
}

func TestOpenAIClientChatEmptyChoicesIsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[]}`)
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "k", 0, 0)
	if _, err := client.Chat(context.Background(), "s", "u"); err == nil {
		t.Fatal("expected an error for empty choices")
	}
}

func TestOpenAIClientChatHTTPErrorIsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"invalid key"}}`)
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "bad-key", 0, 0)
	if _, err := client.Chat(context.Background(), "s", "u"); err == nil {
		t.Fatal("expected an error for HTTP 401")
	}
}

// TestOpenAIClientChatStream exercises the real SSE wire format (data: lines,
// a [DONE] sentinel) — not Ollama's NDJSON, which is why this needs its own
// server-side fixture distinct from client_test.go's ChatStream coverage.
func TestOpenAIClientChatStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("test server does not support flushing")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []string{"Hel", "lo", ", ", "world"}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", c)
			flusher.Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "k", 0, 0)
	var streamed strings.Builder
	full, err := client.ChatStream(context.Background(), "system", "user", func(chunk string) {
		streamed.WriteString(chunk)
	})
	if err != nil {
		t.Fatalf("ChatStream failed: %v", err)
	}
	if full != "Hello, world" {
		t.Errorf("expected full accumulated text 'Hello, world', got %q", full)
	}
	if streamed.String() != full {
		t.Errorf("onChunk accumulation %q did not match returned full text %q", streamed.String(), full)
	}
}

func TestStreamsReportTheTokenCounts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat" {
			fmt.Fprintln(w, `{"message":{"content":"ok"},"done":false}`)
			fmt.Fprintln(w, `{"done":true,"prompt_eval_count":900,"eval_count":7}`)
			return
		}
		var req struct {
			StreamOptions struct {
				IncludeUsage bool `json:"include_usage"`
			} `json:"stream_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.StreamOptions.IncludeUsage {
			t.Errorf("the request does not ask for the token counts: %v", err)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1200,\"completion_tokens\":34}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	history := []Message{{Role: "user", Content: "hi"}}
	for name, tc := range map[string]struct {
		stream func(context.Context) (string, error)
		want   Usage
	}{
		"openai": {func(ctx context.Context) (string, error) {
			return NewOpenAIClient(server.URL, "m", "k", 0, 0).ChatHistoryStream(ctx, "s", history, nil)
		}, Usage{InputTokens: 1200, OutputTokens: 34}},
		"ollama": {func(ctx context.Context) (string, error) {
			return NewClient(server.URL, "m").ChatHistoryStream(ctx, "s", history, nil)
		}, Usage{InputTokens: 900, OutputTokens: 7}},
	} {
		var got Usage
		if _, err := tc.stream(WithUsage(context.Background(), &got)); err != nil || got != tc.want {
			t.Errorf("%s: got %+v, err %v, want %+v", name, got, err, tc.want)
		}
	}
}

func TestOpenAIClientChatHistoryStreamIncludesHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		// system + 2 history turns
		if len(req.Messages) != 3 {
			t.Fatalf("expected 3 messages (system + 2 history), got %d: %+v", len(req.Messages), req.Messages)
		}
		if req.Messages[1].Content != "first turn" || req.Messages[2].Content != "second turn" {
			t.Fatalf("history not forwarded correctly: %+v", req.Messages)
		}
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ack\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "k", 0, 0)
	history := []Message{
		{Role: "user", Content: "first turn"},
		{Role: "assistant", Content: "second turn"},
	}
	full, err := client.ChatHistoryStream(context.Background(), "system", history, nil)
	if err != nil {
		t.Fatalf("ChatHistoryStream failed: %v", err)
	}
	if full != "ack" {
		t.Errorf("unexpected response: %q", full)
	}
}

func TestOpenAIClientModel(t *testing.T) {
	client := NewOpenAIClient("http://example.invalid", "z-ai/glm-5.2:free", "k", 0, 0)
	if got := client.Model(); got != "z-ai/glm-5.2:free" {
		t.Errorf("Model() = %q, want z-ai/glm-5.2:free", got)
	}
}

func TestOpenAIClientNilSafe(t *testing.T) {
	var client *OpenAIClient
	if client.Model() != "" {
		t.Error("expected empty Model() on nil client")
	}
	if _, err := client.Chat(context.Background(), "s", "u"); err == nil {
		t.Error("expected an error calling Chat on nil client")
	}
	if _, err := client.ChatStream(context.Background(), "s", "u", nil); err == nil {
		t.Error("expected an error calling ChatStream on nil client")
	}
	if _, err := client.ChatHistoryStream(context.Background(), "s", nil, nil); err == nil {
		t.Error("expected an error calling ChatHistoryStream on nil client")
	}
}

func TestOpenAIClientSetsOpenRouterHeaders(t *testing.T) {
	// Verify providerTransport injects OpenRouter headers and keeps the bearer
	// token on requests targeting openrouter.ai without touching the network.
	var captured *http.Request
	tr := providerTransport{
		headers: DetectProvider("https://openrouter.ai/api/v1", "sk-or-test").Headers(),
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			captured = req
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
				Header:     make(http.Header),
			}, nil
		}),
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://openrouter.ai/api/v1/chat/completions", http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer sk-or-test")
	if _, err := tr.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip failed: %v", err)
	}
	if captured == nil {
		t.Fatal("expected request to reach base transport")
	}
	if captured.Header.Get("HTTP-Referer") == "" {
		t.Error("expected HTTP-Referer header for openrouter.ai target")
	}
	if captured.Header.Get("X-Title") == "" {
		t.Error("expected X-Title header for openrouter.ai target")
	}
	if got := captured.Header.Get("Authorization"); got != "Bearer sk-or-test" {
		t.Errorf("Authorization = %q, want Bearer sk-or-test", got)
	}
}

func TestOpenAIClientContextOverflowErrorIsRecognized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"This model's maximum context length is 32768 tokens.","code":"context_length_exceeded"}}`)
	}))
	defer server.Close()

	client := NewOpenAIClient(server.URL, "m", "k", 0, 0)
	_, err := client.Chat(context.Background(), "s", "u")
	if err == nil {
		t.Fatal("expected error for HTTP 400 context overflow")
	}
	if !IsContextOverflow(err) {
		t.Fatalf("IsContextOverflow(%q) = false, want true", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
