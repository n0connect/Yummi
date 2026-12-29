package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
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
	// commandGrace is how much longer the loop waits for a command than the
	// sandbox lets it run, so that it gets the output and the sandbox's own
	// message instead of giving up at the same moment.
	commandGrace = 30 * time.Second
	// subAgentSteps bounds one specialist handoff so delegated subtasks cannot
	// exceed the parent task's default step budget; if a specialist runs out,
	// the parent can pass resume_task_id to continue it deliberately.
	subAgentSteps   = 15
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
}

// agentParts is what every runner is built from, top level or specialist.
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
	parts.roles, parts.hints = loadRoles(cfg, loop.skills)

	loop.runner = parts.runner()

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
	skill.MigrateLegacyDir(cfg.AutoSkillDir)
	approved, err := skill.LoadDirWithOrigin(cfg.AutoSkillDir, "auto")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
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

// loadRoles reads the specialist definitions (persona, skills, routing text).
func loadRoles(cfg *config.Config, skills *skill.Registry) ([]agent.SubAgentDef, map[string]string) {
	roles, err := agent.LoadSubAgentDefs(filepath.Join(cfg.PersonaDir, "subagents"),
		func(name string) bool {
			_, ok := skills.Lookup(name)
			return ok
		})
	if err != nil {
		logging.Failure("continuing without delegation", err)
	}
	hints := make(map[string]string, len(roles))
	for _, role := range roles {
		hints[role.Role] = role.Route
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

// runner builds the agent: one generalist and its specialists.
func (p *agentParts) runner() agent.TaskRunner {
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
	// Each role is also scoped to its relevant tool groups (least privilege +
	// smaller per-turn tool schema overhead).
	specialists := make(map[string]*eino.Runner, len(p.roles))
	for _, role := range p.roles {
		c := base
		c.Persona = role.Persona()
		c.Skills = p.loop.skills.Subset(role.Skills)
		c.StepBudget = subAgentSteps
		c.AllowedToolGroups = roleToolGroups(role)
		specialists[role.Role] = p.newRunner(c)
	}

	top := base
	top.Persona = p.persona
	top.Skills = p.loop.skills
	top.StepBudget = agent.DefaultStepBudget
	top.SubAgents = specialists
	top.SubAgentHints = p.hints
	top.SubAgentTimeout = subAgentTimeout
	provider := firstNonEmpty(p.cfg.EinoProvider, string(llm.DetectProvider(m.baseURL, m.apiKey)))
	slog.Info("agent ready", "specialists", len(specialists),
		"model", m.name, "base_url", m.baseURL, "provider", provider)
	return p.newRunner(top)
}

func (p *agentParts) newRunner(c eino.Config) *eino.Runner {
	return eino.NewRunner(p.svc.tasks, p.svc.assistant.Validator(),
		agent.NewStoreExecer(p.svc.executions, p.svc.commandHardCap()), c)
}

func roleToolGroups(role agent.SubAgentDef) []string {
	if len(role.ToolGroups) > 0 {
		return role.ToolGroups
	}
	switch role.Role {
	case "osint":
		return []string{"research", "browser", "catalog"}
	case "code-review":
		return []string{"shell", "research"}
	case "reversing", "forensics":
		return []string{"shell", "terminal", "catalog"}
	case "web", "api", "identity", "ai-redteam":
		return []string{"shell", "browser", "scan", "research", "catalog"}
	case "recon":
		return []string{"shell", "scan", "research", "catalog"}
	case "cloud":
		return []string{"shell", "research", "catalog"}
	default:
		// active-directory, exploit, post-exploit, services, wireless
		return []string{"shell", "scan", "terminal", "catalog"}
	}
}
