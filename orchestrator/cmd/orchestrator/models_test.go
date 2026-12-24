package main

import (
	"testing"

	"github.com/n0connect/yummi/orchestrator/internal/config"
)

func TestResolveModelsMirrorsOllamaWithoutOverrides(t *testing.T) {
	m := resolveModels(&config.Config{OllamaURL: "http://ollama:11434/", OllamaModel: "gpt-oss:20b", OllamaNumCtx: 8192})
	if m.eino.baseURL != "http://ollama:11434/v1" || m.eino.name != "gpt-oss:20b" || m.eino.numCtx != 8192 {
		t.Fatalf("eino target = %+v", m.eino)
	}
	if m.eino.planTimeout != localPlanTimeout || m.preloadNumCtx != 8192 {
		t.Fatalf("a local target needs the long timeout and its own window: %+v", m)
	}
}

func TestResolveModelsPreloadsTheLargerWindowOnlyForTheSameServer(t *testing.T) {
	cfg := config.Config{OllamaURL: "http://ollama:11434", OllamaModel: "m", OllamaNumCtx: 8192, EinoModelNumCtx: 65536}
	if m := resolveModels(&cfg); m.preloadNumCtx != 65536 {
		t.Fatalf("Ollama fixes the window with the first call; got %d", m.preloadNumCtx)
	}
	cfg.EinoModelBaseURL = "https://openrouter.ai/api/v1"
	m := resolveModels(&cfg)
	if m.preloadNumCtx != 8192 || m.eino.numCtx != 65536 || m.eino.planTimeout != 0 {
		t.Fatalf("another server must not inflate the local window: %+v", m)
	}
}
