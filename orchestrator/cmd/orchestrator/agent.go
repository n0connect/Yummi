package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/agent/eino"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
)

const (
	backendEino  = "eino"
	backendGraph = "graph"

	// commandGrace is how much longer the loop waits for a command than the
	// sandbox lets it run, so that it gets the output and the sandbox's own
	// message instead of giving up at the same moment.
	commandGrace = 30 * time.Second
	// subAgentSteps: a HANDOFF delegates one focused subtask, so the specialist
	// gets more tool calls for it than the generalist loop has for open-ended
	// work. subAgentTimeout is the wall clock those steps run against; sized for
	// 15 steps, it and not the step count would become the limiter.
	subAgentSteps   = 40
	subAgentTimeout = 20 * time.Minute

	breakerFailures = 3
	breakerCooldown = 60 * time.Second

	curatorQueue   = 32
	curatorTimeout = 2 * time.Minute
)

// agentLoop is what the API needs from the agent. The zero value means that the
// agent is off: every member is nil, and the handlers answer "unavailable".
type agentLoop struct {
	runner  agent.TaskRunner
	llm     *llm.Resilient // for /llm/status: breaker and latency snapshot
	skills  *skill.Registry
	curator *skillcurator.Worker
	// schemaHints are also consulted by the single-command approve path
	// (HandleChatApprove). A nil map never matches there, which leaves that path
	// on plain shell commands.
	schemaHints map[string]string
}

// agentParts is what every runner is built from, top level or specialist,
// graph or Eino.
type agentParts struct {
	cfg       *config.Config
	models    models
	svc       *services
	loop      *agentLoop
	persona   agent.AgentPersona
	roles     []agent.SubAgentDef
	hints     map[string]string
	retrieval knowledge.RetrievalStrategy
	curate    func(context.Context, skillcurator.Trajectory)
}

// buildAgent assembles the agent loop. Without a model or without its persona
// the loop cannot run, and is left off rather than improvised.
func buildAgent(ctx context.Context, cfg *config.Config, m models, svc *services) agentLoop {
	var loop agentLoop
	if svc.assistant == nil || svc.assistant.LLM() == nil {
		return loop
	}
	persona, err := agent.LoadAgentPersona(cfg.PersonaDir)
	if err != nil {
		logging.Failure("agent loop disabled", err, "persona_dir", cfg.PersonaDir)
		return loop
	}

	loop.skills = loadSkills(cfg)
	loop.llm = newResilientLLM(cfg, svc)
	// Skill drafting runs in a bounded worker; finishing a task only enqueues.
	loop.curator = skillcurator.NewWorker(
		skillcurator.NewCurator(svc.curator, loop.llm.Chat, loop.skills), curatorQueue, curatorTimeout)
	loop.curator.Start(ctx)

	parts := agentParts{
		cfg: cfg, models: m, svc: svc, loop: &loop, persona: persona,
		retrieval: newRetrieval(cfg, svc),
		curate: func(_ context.Context, traj skillcurator.Trajectory) {
			loop.curator.Submit(traj) // a full queue is logged by the worker
		},
	}
	parts.roles, parts.hints = loadRoles(cfg)

	// The graph backend, and with it the approve path, gets the sandbox tools as
	// one names-only line. An unreachable sandbox leaves it on shell commands.
	catalog, hints := buildMCPCatalog(ctx, svc.sandboxMCP)
	loop.schemaHints = hints

	// Chosen at start, not at build time: graph is a tag-protocol state machine
	// for small local models, eino uses native tool calling. A HANDOFF never
	// crosses from one engine's semantics into the other's, so specialists are
	// built on the same backend (see agent.SubAgentRunner).
	if cfg.AgentBackend == backendEino {
		loop.runner = parts.einoRunner()
	} else {
		loop.runner = parts.graphRunner(catalog)
	}

	resumed, err := loop.runner.ResumeRecovered()
	if err != nil {
		logging.Failure("resume recovered tasks", err, "resumed", resumed)
	} else if resumed > 0 {
		slog.Info("recovered tasks resumed", "count", resumed)
	}
	return loop
}

// loadSkills reads the shipped playbooks (injected into prompts, no exec path)
// and the operator-approved generated ones, which live in a writable directory
// of their own so that the shipped persona stays read-only and auditable.
func loadSkills(cfg *config.Config) *skill.Registry {
	skills, err := skill.LoadDir(filepath.Join(cfg.PersonaDir, "skills"))
	if err != nil {
		logging.Failure("continuing without skills", err)
		skills = skill.New(nil)
	}
	approved, err := skill.LoadDirWithOrigin(cfg.AutoSkillDir, "auto")
	if err != nil {
		if !os.IsNotExist(err) {
			logging.Failure("continuing without approved skills", err, "dir", cfg.AutoSkillDir)
		}
		return skills
	}
	for _, s := range approved.All() {
		if err := skills.Upsert(s); err != nil {
			logging.Failure("approved skill skipped", err, "name", s.Name)
		}
	}
	return skills
}

// loadRoles reads the specialist definitions (persona, skills, routing hint).
// They do not depend on the backend; only the runner built from them does.
func loadRoles(cfg *config.Config) ([]agent.SubAgentDef, map[string]string) {
	roles, err := agent.LoadSubAgentDefs(filepath.Join(cfg.PersonaDir, "subagents"))
	if err != nil {
		logging.Failure("continuing without delegation", err)
	}
	hints := make(map[string]string, len(roles))
	for _, role := range roles {
		hints[role.Role] = role.RoutingHint
	}
	return roles, hints
}

func newRetrieval(cfg *config.Config, svc *services) knowledge.RetrievalStrategy {
	structured := knowledge.NewStructuredRetrieval(svc.knowledge)
	if svc.embedder == nil {
		return structured
	}
	return knowledge.NewSemanticRetrieval(svc.knowledge, svc.embedder, cfg.OllamaEmbedModel, structured)
}

// newResilientLLM wraps the loop's model in a circuit breaker with a latency
// tracker and an optional downgrade to a lighter LOCAL model (no cloud routing).
// Without a fallback it still fails fast and tracks health.
func newResilientLLM(cfg *config.Config, svc *services) *llm.Resilient {
	primary := svc.assistant.LLM()
	var fallback llm.ChatFunc
	name := cfg.OllamaFallbackModel
	if name == primary.Model() {
		name = ""
	}
	if name != "" {
		fallback = llm.NewClient(cfg.OllamaURL, name).Chat
		slog.Info("agent LLM fallback configured", "primary", primary.Model(), "fallback", name)
	}
	return llm.NewResilient(primary.Chat, fallback, primary.Model(), name, breakerFailures, breakerCooldown)
}

// ── graph backend ────────────────────────────────────────────────────────────

func (p *agentParts) graphRunner(catalog string) agent.TaskRunner {
	base := agent.Config{
		Knowledge:      p.svc.knowledge,
		Retrieval:      p.retrieval,
		SkillCurator:   p.curate,
		MCPExec:        agent.NewStoreMCPExecer(p.svc.executions, p.svc.commandHardCap()),
		MCPCatalog:     catalog,
		MCPSchemaHints: p.loop.schemaHints,
		LocalModel:     p.cfg.UsesLocalModel(),
		// Half of the model's real context window holds raw observations, the
		// other half is headroom for persona, skills, plan and output. A flat
		// budget was too much for small windows and made large ones summarize,
		// and lose exact versions and paths, far too early.
		TokenBudget: p.models.numCtx / 2,
	}

	// Specialists get no SubAgents of their own: handoff depth is exactly 1.
	specialists := make(map[string]agent.SubAgentRunner, len(p.roles))
	for _, role := range p.roles {
		c := base
		c.Persona = role.Persona()
		c.Skills = p.loop.skills.Subset(role.Skills)
		c.StepBudget = subAgentSteps
		specialists[role.Role] = p.newGraphRunner(c)
	}

	top := base // approval mode defaults to ask_permission
	top.Persona = p.persona
	top.Skills = p.loop.skills
	top.StepBudget = agent.DefaultStepBudget
	top.SubAgents = specialists
	top.SubAgentHints = p.hints
	top.SubAgentTimeout = subAgentTimeout
	slog.Info("agent backend ready", "backend", backendGraph, "specialists", len(specialists))
	return p.newGraphRunner(top)
}

func (p *agentParts) newGraphRunner(c agent.Config) *agent.Runner {
	return agent.NewRunner(p.svc.tasks, p.loop.llm, p.svc.assistant.Validator(),
		agent.NewStoreExecer(p.svc.executions, p.svc.commandHardCap()), c)
}

// ── eino backend ─────────────────────────────────────────────────────────────

func (p *agentParts) einoRunner() agent.TaskRunner {
	m := p.models.eino
	base := eino.Config{
		ApprovalMode:   agent.ModeAskPermission,
		ModelBaseURL:   m.baseURL,
		ModelName:      m.name,
		ModelAPIKey:    m.apiKey,
		ModelNumCtx:    m.numCtx,
		ModelMaxTokens: m.maxTokens,
		ModelThinking:  p.models.thinking,
		// The goal audit runs on the model that drives the task. The client is
		// stateless, so all runners share one.
		PlanLLM:      eino.NewOpenAIChatClient(m.baseURL, m.name, m.apiKey, m.numCtx, m.maxTokens, m.planTimeout),
		Knowledge:    p.svc.knowledge,
		MCPExec:      agent.NewStoreMCPExecer(p.svc.executions, p.svc.commandHardCap()),
		MCPList:      p.svc.sandboxMCP,
		Retrieval:    p.retrieval,
		SkillCurator: p.curate,
	}

	// Specialists get no SubAgents of their own: handoff depth is exactly 1.
	specialists := make(map[string]agent.SubAgentRunner, len(p.roles))
	for _, role := range p.roles {
		c := base
		c.Persona = role.Persona()
		c.Skills = p.loop.skills.Subset(role.Skills)
		c.StepBudget = subAgentSteps
		specialists[role.Role] = p.newEinoRunner(c)
	}

	top := base
	top.Persona = p.persona
	top.Skills = p.loop.skills
	top.StepBudget = agent.DefaultStepBudget
	top.SubAgents = specialists
	top.SubAgentHints = p.hints
	top.SubAgentTimeout = subAgentTimeout
	provider := firstNonEmpty(p.cfg.EinoProvider, string(llm.DetectProvider(m.baseURL, m.apiKey)))
	slog.Info("agent backend ready", "backend", backendEino, "specialists", len(specialists),
		"model", m.name, "base_url", m.baseURL, "provider", provider)
	return p.newEinoRunner(top)
}

func (p *agentParts) newEinoRunner(c eino.Config) *eino.EinoRunner {
	return eino.NewEinoRunner(p.svc.tasks, p.svc.assistant.Validator(),
		agent.NewStoreExecer(p.svc.executions, p.svc.commandHardCap()), c)
}
