// Package config loads orchestrator configuration.
package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config holds orchestrator runtime configuration.
type Config struct {
	Host                 string `env:"YUMMI_ORCHESTRATOR_HOST" envDefault:"127.0.0.1"`
	Port                 int    `env:"YUMMI_ORCHESTRATOR_PORT" envDefault:"9080"`
	OperatorAllowedPeers string `env:"YUMMI_OPERATOR_ALLOWED_PEERS" envDefault:"127.0.0.1/32,::1/128"` // exact socket peers; never trust forwarded IP headers
	SandboxPolicyAddr    string `env:"YUMMI_SANDBOX_POLICY_ADDR"`                                      // separate sandbox read-only policy listener, empty disables it
	DatabasePath         string `env:"YUMMI_DB_PATH"`
	GatewaySocket        string `env:"YUMMI_GATEWAY_SOCKET" envDefault:"/run/yummi/gateway.sock"`
	SandboxContainer     string `env:"YUMMI_SANDBOX_CONTAINER" envDefault:"yummi-sandbox"`
	// SandboxDesktopAddr is host:port for the sandbox container's own
	// websockify bridge (see docker-compose.yml — the same unified "sandbox"
	// service the agent execs into also runs the desktop stack) —
	// HandleDesktopWSBridge dials this on every /ws/desktop connection.
	// Defaults to the compose service's own DNS name; if the sandbox
	// container itself is down, the dial simply fails with a clean "desktop
	// sandbox unreachable" message per-connection rather than the
	// orchestrator refusing to start.
	SandboxDesktopAddr string `env:"YUMMI_SANDBOX_DESKTOP_ADDR" envDefault:"sandbox:6080"`
	// SandboxExecTimeout bounds a single sandbox command's wall-clock time —
	// see sandbox.Bridge's defaultTimeout doc comment for why the default is
	// generous (real pentest tooling routinely runs long).
	SandboxExecTimeout time.Duration `env:"YUMMI_SANDBOX_EXEC_TIMEOUT"`
	PersonaDir         string        `env:"YUMMI_PERSONA_DIR"`
	AutoSkillDir       string        `env:"YUMMI_AUTO_SKILL_DIR"` // writable store for operator-approved generated skills
	DockerSocket       string        `env:"YUMMI_DOCKER_SOCKET"`
	OllamaURL          string        `env:"YUMMI_OLLAMA_URL"` // empty = disabled
	OllamaModel        string        `env:"YUMMI_OLLAMA_MODEL" envDefault:"gpt-oss:20b"`
	OllamaTier         string        `env:"YUMMI_OLLAMA_TIER"` // "standard" | "expert"; selects a model only when no explicit model is set
	// OllamaNumCtx overrides the resolved profile's context window when positive.
	// Zero keeps the profile default (currently 32768 for both named tiers).
	OllamaNumCtx int `env:"YUMMI_OLLAMA_NUM_CTX"`
	// OllamaThinking overrides the resolved profile's thinking setting;
	// nil keeps the profile default (currently false).
	OllamaThinking      *bool  `env:"YUMMI_OLLAMA_THINKING"`
	OllamaFallbackModel string `env:"YUMMI_OLLAMA_FALLBACK_MODEL"` // optional lighter LOCAL model the agent loop degrades to when the primary repeatedly fails (empty = no downgrade, breaker still trips)
	OllamaEmbedModel    string `env:"YUMMI_OLLAMA_EMBED_MODEL" envDefault:"nomic-embed-text"`
	// EinoModelBaseURL selects an explicit OpenAI-compatible endpoint for
	// the conductor's chat client as well as the agent's.
	// With no override, Eino derives OllamaURL + "/v1" and inherits the
	// configured model/profile. Hosted endpoints receive model context.
	// Explicit URLs must contain the server's path prefix; no "/v1" is
	// automatically appended to an override. Name/key/context configure Eino;
	// see main.go for the values shared with the conductor and planner.
	EinoModelBaseURL string `env:"YUMMI_EINO_MODEL_BASE_URL"`
	EinoModelName    string `env:"YUMMI_EINO_MODEL_NAME"`
	EinoModelAPIKey  string `env:"YUMMI_EINO_MODEL_API_KEY"`
	EinoProvider     string `env:"YUMMI_EINO_PROVIDER"` // name for the log; blank: llm.DetectProvider
	EinoModelNumCtx  int    `env:"YUMMI_EINO_MODEL_NUM_CTX"`
	// EinoModelMaxTokens caps a single ReAct turn's completion size against a
	// metered cloud target (OpenRouter/OpenAI) — see
	// eino.resolveMaxTokens's doc comment for why this exists: left at the
	// default 0, a cloud provider can default max_tokens to the model's
	// absolute output ceiling and reject the whole call if the key's
	// remaining credit can't cover that worst case, even on a turn that
	// never needed anywhere near it (live-observed with gpt-4.1 via
	// OpenRouter). 0 = eino.resolveMaxTokens's own built-in default for a
	// cloud target, uncapped for a local one.
	EinoModelMaxTokens int `env:"YUMMI_EINO_MODEL_MAX_TOKENS"`
	// DataRetentionDays enables internal/retention's background pruning of
	// old chat_messages/agent_activity/executions rows when > 0. 0 (the
	// default) disables it entirely — see internal/retention's package doc
	// for exactly what is and is never pruned.
	DataRetentionDays int `env:"YUMMI_DATA_RETENTION_DAYS"`
}

var envParsers = map[reflect.Type]env.ParserFunc{
	reflect.TypeFor[int](): func(v string) (any, error) {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, nil
		}
		return n, nil
	},
	reflect.TypeFor[time.Duration](): func(v string) (any, error) {
		d, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil {
			return time.Duration(0), nil
		}
		return d, nil
	},
	reflect.TypeFor[bool](): func(v string) (any, error) {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true, nil
		default:
			return false, nil
		}
	},
}

func nonEmptyEnvironment() map[string]string {
	raw := os.Environ()
	out := make(map[string]string, len(raw))
	for _, entry := range raw {
		k, v, ok := strings.Cut(entry, "=")
		if ok && strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	return out
}

// Load reads config from environment variables with sensible defaults.
func Load() *Config {
	home := os.Getenv("YUMMI_HOME")
	if home == "" {
		userHome, _ := os.UserHomeDir()
		home = filepath.Join(userHome, ".yummi")
	}

	envMap := nonEmptyEnvironment()
	explicitOllamaModel := strings.TrimSpace(envMap["YUMMI_OLLAMA_MODEL"])

	cfg := &Config{}
	_ = env.ParseWithOptions(cfg, env.Options{
		Environment: envMap,
		FuncMap:     envParsers,
	})

	if cfg.Port <= 0 {
		cfg.Port = 9080
	}
	if cfg.DatabasePath == "" {
		cfg.DatabasePath = filepath.Join(home, "sessions.db")
	}
	if cfg.PersonaDir == "" {
		cfg.PersonaDir = defaultPersonaDir()
	}
	if cfg.AutoSkillDir == "" {
		cfg.AutoSkillDir = filepath.Join(home, "skills")
	}
	if cfg.DockerSocket == "" {
		cfg.DockerSocket = defaultDockerSocket()
	}

	cfg.SandboxPolicyAddr = strings.TrimSpace(cfg.SandboxPolicyAddr)
	cfg.OllamaTier = strings.TrimSpace(cfg.OllamaTier)
	cfg.OllamaFallbackModel = strings.TrimSpace(cfg.OllamaFallbackModel)
	cfg.EinoModelBaseURL = strings.TrimSpace(cfg.EinoModelBaseURL)
	cfg.EinoModelName = strings.TrimSpace(cfg.EinoModelName)
	cfg.EinoModelAPIKey = strings.TrimSpace(cfg.EinoModelAPIKey)
	cfg.EinoProvider = strings.ToLower(strings.TrimSpace(cfg.EinoProvider))

	// A directly configured model is the most specific choice. Otherwise an
	// explicit tier selects its model; with neither set, gpt-oss:20b is the default.
	if explicitOllamaModel == "" && cfg.OllamaTier != "" {
		if model, ok := tierToModel(cfg.OllamaTier); ok {
			cfg.OllamaModel = model
		}
	}

	return cfg
}

// tierToModel mirrors conductor.DefaultTierRegistry without importing the
// conductor package. Keep this in sync with conductor/tier.go.
func tierToModel(tier string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "standard":
		return "gpt-oss:20b", true
	case "expert":
		return "gpt-oss:120b", true
	default:
		return "", false
	}
}

func defaultPersonaDir() string {
	candidates := []string{
		"persona/v0.1",
		"../persona/v0.1",
	}
	for _, c := range candidates {
		if stat, err := os.Stat(c); err == nil && stat.IsDir() {
			return c
		}
	}
	return "../persona/v0.1"
}

// defaultDockerSocket returns the Docker socket path for the current platform.
// Checks the macOS Docker Desktop socket first, then the standard Linux path.
func defaultDockerSocket() string {
	candidates := []string{
		os.Getenv("HOME") + "/.docker/run/docker.sock",
		"/var/run/docker.sock",
		"/run/docker.sock",
	}
	for _, c := range candidates {
		if c == "/.docker/run/docker.sock" {
			continue // HOME was empty
		}
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	// Fall back to the conventional Linux path even if it doesn't exist yet.
	return "/var/run/docker.sock"
}

// usesCloudModel reports whether an operator has opted the conductor/agent
// loop into a cloud override (YUMMI_EINO_MODEL_BASE_URL) — the same
// "full stop, not just for Eino" decision conductor.NewEngineWithOverrides'
// CloudBaseURL plumbing already makes (see cmd/orchestrator/main.go). Local
// and cloud HTTP timeouts in this file are derived from this single check
// so they can never drift relative to each other, and so a local-model fix
// never silently loosens the cloud path's own failure-detection latency.
func (c *Config) usesCloudModel() bool {
	return c.EinoModelBaseURL != ""
}

// RequestTimeout returns the router-wide non-WebSocket request timeout
// (TimeoutUnlessWebSocket middleware, applied to every route).
// 3 minutes is already generous for a cloud call. A local model needs more:
// live-reproduced on a real 20B model under genuine load, a chat turn that
// chains conductor's intent classification + CreateAndPlan's planning call
// (+ its one parse-retry) blew well past the OLD flat 90s chat-handler
// budget — this router-wide ceiling must be raised in lockstep with
// ChatTimeout below, or it fires first and the inner fix is moot.
func (c *Config) RequestTimeout() time.Duration {
	if c.usesCloudModel() {
		return 3 * time.Minute
	}
	return 270 * time.Second
}

// ChatTimeout returns the /api/v1/chat handler's own context deadline —
// see RequestTimeout's doc comment for why local needs far more budget than
// cloud, and HandleChat's doc comment for why this must stay a few seconds
// below RequestTimeout (the router-wide ceiling) rather than equal to it.
func (c *Config) ChatTimeout() time.Duration {
	if c.usesCloudModel() {
		return 90 * time.Second
	}
	return 240 * time.Second
}
