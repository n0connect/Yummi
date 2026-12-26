package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/config"
)

func TestResolveModelsMirrorsOllamaWithoutOverrides(t *testing.T) {
	m := resolveModels(context.Background(), &config.Config{OllamaURL: "http://ollama:11434/", OllamaModel: "gpt-oss:20b", OllamaNumCtx: 8192})
	if m.eino.baseURL != "http://ollama:11434/v1" || m.eino.name != "gpt-oss:20b" || m.eino.numCtx != 8192 {
		t.Fatalf("eino target = %+v", m.eino)
	}
	if m.eino.planTimeout != localPlanTimeout || m.preloadNumCtx != 8192 {
		t.Fatalf("a local target needs the long timeout and its own window: %+v", m)
	}
}

func TestResolveModelsPreloadsTheLargerWindowOnlyForTheSameServer(t *testing.T) {
	cfg := config.Config{OllamaURL: "http://ollama:11434", OllamaModel: "m", OllamaNumCtx: 8192, EinoModelNumCtx: 65536}
	if m := resolveModels(context.Background(), &cfg); m.preloadNumCtx != 65536 {
		t.Fatalf("Ollama fixes the window with the first call; got %d", m.preloadNumCtx)
	}
	cfg.EinoModelBaseURL = "https://openrouter.ai/api/v1"
	m := resolveModels(context.Background(), &cfg)
	if m.preloadNumCtx != 8192 || m.eino.numCtx != 65536 || m.eino.planTimeout != 0 {
		t.Fatalf("another server must not inflate the local window: %+v", m)
	}
}

func TestResolveModelsDoesNotApplyOllamaWindowToCloudModel(t *testing.T) {
	cfg := config.Config{
		OllamaURL:        "http://ollama:11434",
		OllamaModel:      "gpt-oss:20b",
		OllamaNumCtx:     32768,
		EinoModelBaseURL: "https://api.openai.com/v1",
		EinoModelName:    "gpt-4.1",
		EinoModelAPIKey:  "sk-test",
	}
	m := resolveModels(context.Background(), &cfg)
	if m.eino.numCtx != 0 {
		t.Fatalf("cloud model without override must not inherit Ollama num_ctx, got %d", m.eino.numCtx)
	}
}

func TestResolveModelsOpenRouterContextLengthPrecedenceAndFallback(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("HTTP-Referer") != "" || r.Header.Get("X-Title") != "" {
			t.Errorf("unexpected identifying header on /models: %+v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"nvidia/nemotron-3.5-lightning:free","context_length":1000000}]}`))
	}))
	t.Cleanup(srv.Close)

	// 1. Explicit YUMMI_EINO_MODEL_NUM_CTX takes precedence and skips /models fetch.
	explicit := resolveModels(context.Background(), &config.Config{
		EinoProvider:     "openrouter",
		EinoModelBaseURL: srv.URL + "/api/v1",
		EinoModelName:    "nvidia/nemotron-3.5-lightning:free",
		EinoModelAPIKey:  "sk-or-secret",
		EinoModelNumCtx:  128000,
	})
	if explicit.eino.numCtx != 128000 || hits.Load() != 0 {
		t.Fatalf("explicit override got numCtx=%d hits=%d, want 128000 and 0 hits", explicit.eino.numCtx, hits.Load())
	}

	// 2. Without explicit override, OpenRouter /models supplies context_length.
	discovered := resolveModels(context.Background(), &config.Config{
		EinoProvider:     "openrouter",
		EinoModelBaseURL: srv.URL + "/api/v1",
		EinoModelName:    "nvidia/nemotron-3.5-lightning:free",
		EinoModelAPIKey:  "sk-or-secret",
	})
	if discovered.eino.numCtx != 1_000_000 || hits.Load() != 1 {
		t.Fatalf("discovered got numCtx=%d hits=%d, want 1000000 and 1 hit", discovered.eino.numCtx, hits.Load())
	}

	// 3. Unreachable catalog is non-fatal and yields 0 (unknown, never 32768).
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	offline := resolveModels(context.Background(), &config.Config{
		EinoProvider:     "openrouter",
		EinoModelBaseURL: closedURL + "/api/v1",
		EinoModelName:    "nvidia/nemotron-3.5-lightning:free",
		EinoModelAPIKey:  "sk-or-secret",
	})
	if offline.eino.numCtx != 0 {
		t.Fatalf("unreachable catalog must fall back to 0 (unknown), got %d", offline.eino.numCtx)
	}
}
