// Package api defines the HTTP routes and handlers for orchestrator.
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/config"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/health"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/llm"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/sandbox"
	"github.com/n0connect/yummi/orchestrator/internal/session"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
)

// Deps is what the routes are served from. A nil member switches its feature off:
// the handlers answer with a coded "unavailable" instead of failing.
type Deps struct {
	Config  *config.Config
	Logs    *logging.Buffer
	Metrics *health.Aggregator
	Version string

	Sessions   *session.Manager
	Knowledge  *knowledge.Store
	Executions *execution.Store

	Assistant *conductor.Engine
	Approvals *conductor.ApprovalStore
	Ollama    *llm.Client

	Bridge    *sandbox.Bridge
	Gateway   *gateway.Client
	Terminals agentTerminalCaller

	Tasks    *agent.Store
	Runner   agent.TaskRunner
	AgentLLM *llm.Resilient

	Skills        *skill.Registry
	PendingSkills *skillcurator.Store
	SkillWorker   *skillcurator.Worker
}

// NewRouter creates the Chi router with all routes.
func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()
	eventHub := NewEventHub(d.Executions, d.Tasks, d.Metrics, d.PendingSkills, d.Assistant)
	decisions := NewDecisionService(d.Approvals, d.Executions, d.Tasks, d.Runner, d.Gateway, d.Sessions, d.Assistant, eventHub)

	// Middleware
	// Note: chi's middleware.RealIP is deliberately not used — it's deprecated
	// as of chi v5.3.0 (GHSA-3fxj-6jh8-hvhx et al., IP spoofing via blind trust
	// of client-supplied XFF/X-Real-IP/True-Client-IP headers) and nothing in
	// this codebase ever reads the RemoteAddr it would rewrite.
	r.Use(middleware.RequestID)
	r.Use(LoggingMiddleware)
	r.Use(middleware.Recoverer)
	peers := d.Config.OperatorAllowedPeers
	if peers == "" {
		peers = "127.0.0.1/32,::1/128"
	}
	r.Use(OperatorAccess(peers))
	r.Use(TimeoutUnlessWebSocket(d.Config.RequestTimeout()))
	r.Use(CORSMiddleware)

	// Health check (container probes, CLI readiness)
	r.Get("/healthz", HandleHealthz)

	// REST API
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(JSONContentType)
		r.Use(BodyLimit)

		// Sessions
		r.Get("/sessions", HandleListSessions(d.Sessions))
		r.Post("/sessions", HandleCreateSession(d.Sessions, eventHub))
		r.Get("/sessions/{id}", HandleGetSession(d.Sessions))
		r.Get("/sessions/{id}/messages", HandleListMessages(d.Sessions))
		r.Patch("/sessions/{id}", HandleUpdateSession(d.Sessions, eventHub))
		r.Delete("/sessions/{id}", HandleDeleteSession(d.Sessions, eventHub))

		// Targets (owned by the knowledge store)
		r.Get("/sessions/{sessionID}/targets", HandleListTargets(d.Knowledge))
		r.Post("/sessions/{sessionID}/targets", HandleCreateTarget(d.Knowledge))

		// Findings (owned by the knowledge store)
		r.Get("/sessions/{sessionID}/findings", HandleListFindings(d.Knowledge))
		r.Post("/sessions/{sessionID}/findings", HandleCreateFinding(d.Knowledge))

		// Assets (ASM & Asset Matrix)
		r.Get("/sessions/{sessionID}/assets", HandleListAssets(d.Knowledge))
		r.Post("/sessions/{sessionID}/assets", HandleCreateAsset(d.Knowledge))

		// Program scope (bug-bounty program scope bookkeeping — distinct from
		// the gateway's own network-egress scope; never gates execution)
		r.Get("/sessions/{sessionID}/scope-rules", HandleListScopeRules(d.Knowledge))
		r.Post("/sessions/{sessionID}/scope-rules", HandleCreateScopeRules(d.Knowledge))
		r.Delete("/sessions/{sessionID}/scope-rules/{ruleID}", HandleDeleteScopeRule(d.Knowledge))
		r.Post("/sessions/{sessionID}/scope-rules/classify", HandleClassifyScope(d.Knowledge))

		// Reports (Multi-format Pentest & Bug Bounty Report Generator)
		r.Get("/sessions/{sessionID}/report", HandleGenerateReport(d.Knowledge, d.Sessions))

		// TRACE observability — read-only views of the agent's world model.
		r.Get("/sessions/{sessionID}/activity", HandleListActivity(d.Tasks))
		r.Get("/sessions/{sessionID}/context", HandleListContext(d.Knowledge))
		r.Delete("/sessions/{sessionID}/context/{key}", HandleDeleteContext(d.Knowledge))
		r.Get("/tactics", HandleListTactics(d.Knowledge))
		r.Get("/skills", HandleListSkills(d.Skills))
		r.Get("/skills/usage", HandleSkillUsageStats(d.Tasks))
		r.Get("/skills/pending", HandleListPendingSkills(d.PendingSkills))
		r.Post("/skills/pending/{id}/approve", HandleApprovePendingSkill(d.PendingSkills, d.Skills, autoSkillDir(d.Config)))
		r.Post("/skills/pending/{id}/reject", HandleRejectPendingSkill(d.PendingSkills))
		r.Post("/skills/propose", HandleProposeSkillTrajectory(d.SkillWorker))
		// Operator briefing — "operator drives, AI assists": the same
		// accumulated knowledge the agent is fed (matching skills, tactics,
		// findings on record), surfaced for the operator's own manual work.
		r.Get("/operator/briefing", HandleOperatorBriefing(d.Skills, d.Knowledge))
		r.Get("/agent/roles", HandleListRoles(d.Runner))
		r.Get("/agent/capabilities", HandleAgentCapabilities(d.Runner))
		r.Get("/agent/delegations", HandleListDelegations(d.Runner))
		r.Post("/agent/delegations/{id}/interrupt", HandleInterruptDelegation(d.Runner))
		r.Get("/sessions/{sessionID}/audit", HandleListAudit(d.Sessions))
		r.Get("/sessions/{sessionID}/decisions", HandleListDecisions(decisions))
		r.Post("/decisions/{id}", HandleResolveDecision(decisions))
		r.Get("/sessions/{sessionID}/executions", HandleListExecutions(d.Executions))
		r.Get("/executions/{id}", HandleGetExecution(d.Executions))
		r.Post("/executions/{id}/cancel", HandleCancelExecution(d.Executions, d.Sessions))
		r.Post("/executions/{id}/resolve-egress", handleResolveEgressWithDecisions(decisions))
		r.Post("/executions/{id}/resolve-threat", handleResolveThreatWithDecisions(decisions))

		// gateway status
		r.Get("/gateway/status", HandleGatewayStatus(d.Gateway))

		// gateway rule management & audit log
		r.Get("/gateway/rules", HandleGatewayRules(d.Gateway))
		r.Post("/gateway/rules", HandleGatewayAddRule(d.Gateway))
		r.Delete("/gateway/rules/{id}", HandleGatewayRemoveRule(d.Gateway))
		r.Get("/gateway/audit", HandleGatewayAudit(d.Gateway))
		r.Get("/gateway/fingerprint", HandleGatewayFingerprintConfig(d.Gateway))
		r.Get("/gateway/egress-mode", HandleGatewayEgressMode(d.Gateway))
		r.Post("/gateway/egress-mode", HandleGatewaySetEgressMode(d.Gateway))
		r.Get("/gateway/hostname-policy", HandleGatewayHostnamePolicy(d.Gateway))
		r.Post("/gateway/hostname-policy", HandleGatewayAddHostnameRule(d.Gateway))
		r.Delete("/gateway/hostname-policy", HandleGatewayRemoveHostnameRule(d.Gateway))

		// sandbox status & direct exec
		r.Get("/sandbox/status", HandleSandboxStatus(d.Bridge))
		r.Post("/sandbox/exec", HandleSandboxExec(d.Bridge, d.Gateway, d.Sessions))
		r.Post("/sandbox/upload", HandleSandboxUpload(d.Bridge, d.Sessions))

		// Proxy & traffic ingestion d.Bridge
		r.Get("/proxy/status", HandleProxyStatus())
		r.Post("/proxy/inject", HandleProxyInject(d.Knowledge, d.Sessions))

		// System aggregated status, metrics & debug log stream
		r.Get("/system/status", HandleSystemStatus(d.Bridge, d.Gateway, d.Config.DockerSocket, d.Assistant, d.Version))
		r.Get("/system/health-metrics", HandleHealthMetrics(d.Metrics))
		r.Get("/system/logs", HandleSystemLogs(d.Logs))
		r.Get("/system/web-search", HandleGetWebSearch(d.Bridge))
		r.Post("/system/web-search", HandleSetWebSearch(d.Bridge, d.Sessions))
		r.Get("/llm/status", HandleLLMStatus(d.Ollama, d.AgentLLM))

		// Chat
		r.Post("/chat", handleChatWithDecisions(d.Assistant, d.Approvals, d.Executions, d.Sessions, d.Runner, d.Tasks, d.Config.ChatTimeout(), decisions))
		r.Post("/chat/approve", handleChatApproveWithDecisions(decisions))

		// Agent approval mode
		r.Get("/agent/mode", HandleGetApprovalMode(d.Runner))
		r.Post("/agent/mode", HandleSetApprovalMode(d.Runner))

		// Agent-owned terminals: read-only watch view (control stays with the agent),
		// plus one sanctioned operator write — ending a session outright (see
		// agent_terminals.go's HandleCloseAgentTerminal doc comment).
		r.Get("/agent-terminals", HandleListAgentTerminals(d.Terminals))
		r.Get("/agent-terminals/{id}", HandleReadAgentTerminal(d.Terminals))
		r.Delete("/agent-terminals/{id}", HandleCloseAgentTerminal(d.Terminals))

		// Agent tasks
		r.Post("/tasks", HandleCreateTask(d.Runner))
		r.Get("/tasks/{id}", HandleGetTask(d.Tasks))
		r.Get("/sessions/{sessionID}/tasks", HandleListTasks(d.Tasks))
		r.Post("/tasks/{id}/start", HandleStartTask(d.Runner))
		r.Post("/tasks/{id}/stop", HandleStopTask(d.Runner))
		r.Post("/tasks/{id}/approve", handleApproveTaskWithDecisions(decisions))
		r.Post("/tasks/{id}/auto-approve", HandleSetTaskAutoApprove(d.Runner))
	})

	// WebSocket
	r.Get("/ws/terminal", HandleTerminalWSBridge(d.Bridge))
	r.Get("/ws/desktop", HandleDesktopWSBridge(d.Config.SandboxDesktopAddr))
	r.Get("/ws/events", HandleEventHubWS(eventHub))

	return r
}

// autoSkillDir is where an approved curator-drafted skill is written — the
// same skills/ directory skill.LoadDir already reads at startup, so an
// approval this session is picked up on the next restart even if the
// in-process registry Add() were ever bypassed.
func autoSkillDir(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	return cfg.AutoSkillDir
}
