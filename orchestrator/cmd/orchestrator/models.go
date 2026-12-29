package main

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
)

const (
	preloadTimeout = 120 * time.Second
	// localPlanTimeout: a local model needs minutes on a large audit prompt.
	localPlanTimeout = 5 * time.Minute
)

// models says which model serves which part of the program. It is resolved once,
// so that the conductor and the agent cannot disagree.
type models struct {
	// numCtx and thinking are the tier defaults with the operator's overrides,
	// the same values conductor.NewEngineWithOverrides applies to its own calls.
	numCtx   int
	thinking bool
	eino     einoModel
	// preloadNumCtx is the context window Ollama has to allocate, see preload.
	preloadNumCtx int
}

// einoModel is the target of Eino's OpenAI-compatible calls. Without any
// YUMMI_EINO_MODEL_* override it mirrors the conductor's Ollama configuration.
type einoModel struct {
	baseURL string
	name    string
	apiKey  string
	numCtx  int
	// maxTokens needs no fallback: 0 already means the right thing
	// (eino.resolveMaxTokens caps a metered cloud target and leaves a local one
	// uncapped).
	maxTokens int
	// planTimeout is 0 for a cloud target, which keeps NewOpenAIChatClient's own
	// tighter default: a hosted call never needs more.
	planTimeout time.Duration
}

func resolveModels(ctx context.Context, cfg *config.Config) models {
	tier := conductor.DefaultTierRegistry().Resolve(cfg.OllamaModel)
	m := models{numCtx: tier.NumCtx, thinking: tier.Thinking}
	if cfg.OllamaNumCtx > 0 {
		m.numCtx = cfg.OllamaNumCtx
	}
	if cfg.OllamaThinking != nil {
		m.thinking = *cfg.OllamaThinking
	}

	ollamaCompatURL := strings.TrimSuffix(cfg.OllamaURL, "/") + "/v1"
	m.eino = einoModel{
		baseURL:   firstNonEmpty(cfg.EinoModelBaseURL, ollamaCompatURL),
		name:      firstNonEmpty(cfg.EinoModelName, cfg.OllamaModel),
		apiKey:    cfg.EinoModelAPIKey,
		numCtx:    cfg.EinoModelNumCtx,
		maxTokens: cfg.EinoModelMaxTokens,
	}

	provider := firstNonEmpty(cfg.EinoProvider, string(llm.DetectProvider(m.eino.baseURL, m.eino.apiKey)))
	isSameOllama := cfg.EinoModelBaseURL == "" || m.eino.baseURL == ollamaCompatURL
	isOllama := isSameOllama || cfg.EinoProvider == string(llm.ProviderOllama)

	// Context window precedence:
	//  1. Explicit YUMMI_EINO_MODEL_NUM_CTX (> 0) always wins.
	//  2. OpenRouter: model's reported context_length from the public /models catalog.
	//  3. Ollama: the resolved local tier / YUMMI_OLLAMA_NUM_CTX window.
	//  4. Other providers: 0 (unknown; the UI shows only used tokens).
	if m.eino.numCtx <= 0 {
		switch {
		case provider == string(llm.ProviderOpenRouter):
			ctxLen, err := llm.FetchOpenRouterContextLength(ctx, m.eino.baseURL, m.eino.name)
			if err != nil {
				slog.Warn("openrouter model catalog unavailable; continuing with unknown context window",
					"model", m.eino.name, "error", err)
			} else if ctxLen > 0 {
				m.eino.numCtx = ctxLen
			}
		case isOllama:
			m.eino.numCtx = m.numCtx
		}
	}

	m.preloadNumCtx = m.numCtx
	if isSameOllama {
		// Eino's calls go to the same Ollama instance.
		m.eino.planTimeout = localPlanTimeout
		m.preloadNumCtx = max(m.preloadNumCtx, cfg.EinoModelNumCtx)
	}
	return m
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// connectModels builds the conductor and the Ollama clients.
func connectModels(cfg *config.Config, m models, svc *services) {
	svc.assistant = newConductor(cfg, m)
	svc.ollama = llm.NewClient(cfg.OllamaURL, cfg.OllamaModel).WithOptions(preloadOptions(m))

	// Semantic retrieval: an optional local embedding model (a separate Ollama
	// pull) lets procedural memory rank by similarity instead of exact tool
	// name. If it was never pulled, retrieval degrades to the structured one.
	if cfg.OllamaURL != "" && cfg.OllamaEmbedModel != "" {
		svc.embedder = svc.ollama.WithEmbedModel(cfg.OllamaEmbedModel)
		svc.knowledge.SetAsyncEmbedder(svc.embedder, cfg.OllamaEmbedModel)
	}

	// With a cloud override nothing calls the Ollama chat model any more, and
	// keeping a multi-gigabyte model resident for no use is the redundancy such
	// an operator should not pay for. The embedding model is unaffected.
	if cfg.OllamaURL != "" && cfg.EinoModelBaseURL == "" {
		preload(svc.ollama)
	}
}

// newConductor builds the assistant. A base URL the operator set explicitly
// REPLACES Ollama instead of adding to it: classification hands the same goal
// text to the same cloud model the moment a task starts, so running both has no
// privacy benefit (see conductor.ChatBackend). An unset override means "Eino
// mirrors Ollama", and then the conductor stays on Ollama.
func newConductor(cfg *config.Config, m models) *conductor.Engine {
	overrides := conductor.TierOverrides{
		NumCtx:      cfg.OllamaNumCtx,
		Thinking:    cfg.OllamaThinking,
		CloudModel:  m.eino.name,
		CloudAPIKey: m.eino.apiKey,
	}
	if cfg.EinoModelBaseURL != "" {
		overrides.CloudBaseURL = m.eino.baseURL
	}
	assistant, err := conductor.NewEngineWithOverrides(cfg.PersonaDir, cfg.OllamaURL, cfg.OllamaModel, overrides)
	if err != nil {
		logging.Failure("running without conductor", err, "persona_dir", cfg.PersonaDir)
	}
	return assistant
}

// preloadOptions fixes the context window of the first call. Ollama allocates a
// model's KV cache once, sized by whichever request loads it; every later
// request that asks for more is silently served with that size. Live-observed
// twice: with Preload's old hardcoded 16384, and with a preload that ignored
// Eino's larger override. preloadNumCtx is therefore the larger of the two, but
// only when Eino talks to this same instance.
func preloadOptions(m models) llm.Options {
	o := llm.DefaultQwen3Options()
	o.NumCtx = m.preloadNumCtx
	return o
}

// preload loads the model into VRAM before the first request, so that there is
// one cold start. With keep_alive="-1" it stays resident. Failure is not fatal:
// the model is then loaded by the first chat.
func preload(client *llm.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), preloadTimeout)
	defer cancel()
	if err := client.Preload(ctx); err != nil {
		slog.Warn("model preload failed; it will be loaded on the first request", "error", err, "model", client.Model())
		return
	}
	slog.Info("model preloaded", "model", client.Model())
}
