package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"sort"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/n0connect/yummi/orchestrator/internal/agent"
	"github.com/n0connect/yummi/orchestrator/internal/apperr"
	"github.com/n0connect/yummi/orchestrator/internal/conductor"
	"github.com/n0connect/yummi/orchestrator/internal/execution"
	"github.com/n0connect/yummi/orchestrator/internal/gateway"
	"github.com/n0connect/yummi/orchestrator/internal/knowledge"
	"github.com/n0connect/yummi/orchestrator/internal/logging"
	"github.com/n0connect/yummi/orchestrator/internal/session"
	"github.com/n0connect/yummi/orchestrator/internal/skill"
	"github.com/n0connect/yummi/orchestrator/internal/skillcurator"
)

// GatewayStatusView is the wire shape returned by GET /api/v1/gateway/status.
type GatewayStatusView struct {
	Level                  int    `json:"level"`
	RulesActive            bool   `json:"rules_active"`
	UptimeSecs             uint64 `json:"uptime_secs,omitempty"`
	PolicyKernelConsistent bool   `json:"policy_kernel_consistent"`
	EnforcementGeneration  uint64 `json:"enforcement_generation"`
	LastReconcileError     string `json:"last_reconcile_error,omitempty"`
	Status                 string `json:"status"`
	Error                  string `json:"error,omitempty"`
}

// GatewayEgressModeView is the wire shape returned by GET /api/v1/gateway/egress-mode.
type GatewayEgressModeView struct {
	Mode   string `json:"mode,omitempty"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// RegisterOpenAPI mounts Huma's OpenAPI 3.1 specification endpoints
// (/api/v1/openapi.json, /api/v1/openapi.yaml, /api/v1/docs) on r and populates
// the schema registry from the authoritative Go domain types.
func contractSchemaNamer(t reflect.Type, hint string) string {
	for _, entry := range contractSchemas {
		if t == entry.typ {
			return entry.name
		}
	}
	return huma.DefaultSchemaNamer(t, hint)
}

func RegisterOpenAPI(r chi.Router) huma.API {
	cfg := huma.DefaultConfig("Yummi Orchestrator API", "1.0.0")
	cfg.OpenAPIPath = "/api/v1/openapi"
	cfg.DocsPath = "/api/v1/docs"
	cfg.SchemasPath = "/api/v1/schemas"
	cfg.CreateHooks = nil
	cfg.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", contractSchemaNamer)

	humaAPI := humachi.New(r, cfg)
	populateContractSpec(humaAPI.OpenAPI())
	return humaAPI
}

// BuildOpenAPISpec returns the full OpenAPI 3.1 document without starting a
// server, used by cmd/openapi-gen and contract tests.
func BuildOpenAPISpec() *huma.OpenAPI {
	r := chi.NewRouter()
	return RegisterOpenAPI(r).OpenAPI()
}

// OpenAPISpecJSON marshals the authoritative OpenAPI 3.1 specification.
func OpenAPISpecJSON() ([]byte, error) {
	return json.MarshalIndent(BuildOpenAPISpec(), "", "  ")
}

type schemaEntry struct {
	name string
	typ  reflect.Type
}

var contractSchemas = []schemaEntry{
	{"ChatProposal", reflect.TypeFor[conductor.Proposal]()},
	{"ChatResponse", reflect.TypeFor[conductor.ChatResponse]()},
	{"ChatStreamEvent", reflect.TypeFor[conductor.StreamEvent]()},
	{"ExecutionRecord", reflect.TypeFor[execution.Record]()},
	{"SessionSummary", reflect.TypeFor[session.Session]()},
	{"ServerChatMessage", reflect.TypeFor[session.ChatMessage]()},
	{"AuditEvent", reflect.TypeFor[session.AuditEvent]()},
	{"PlanStep", reflect.TypeFor[agent.PlanStep]()},
	{"FindingRecord", reflect.TypeFor[agent.FindingRecord]()},
	{"AgentTask", reflect.TypeFor[agent.Task]()},
	{"DecisionChoice", reflect.TypeFor[DecisionChoice]()},
	{"Decision", reflect.TypeFor[Decision]()},
	{"ResolveDecisionRequest", reflect.TypeFor[ResolveDecisionRequest]()},
	{"ResolveDecisionResult", reflect.TypeFor[ResolveDecisionResult]()},
	{"AgentCapabilities", reflect.TypeFor[agent.BackendCapabilities]()},
	{"AgentDelegationRun", reflect.TypeFor[agent.DelegationRun]()},
	{"ActivityEvent", reflect.TypeFor[agent.ActivityEvent]()},
	{"Target", reflect.TypeFor[knowledge.Target]()},
	{"AssetNode", reflect.TypeFor[knowledge.AssetNode]()},
	{"AssetTree", reflect.TypeFor[knowledge.AssetTree]()},
	{"ProxyStatus", reflect.TypeFor[ProxyStatusResponse]()},
	{"ScopeRule", reflect.TypeFor[knowledge.ScopeRule]()},
	{"ScopeVerdict", reflect.TypeFor[knowledge.ScopeVerdict]()},
	{"Finding", reflect.TypeFor[knowledge.Finding]()},
	{"Tactic", reflect.TypeFor[knowledge.Tactic]()},
	{"PersistentContext", reflect.TypeFor[knowledge.PersistentContext]()},
	{"SkillInfo", reflect.TypeFor[skill.Skill]()},
	{"OperatorBriefing", reflect.TypeFor[OperatorBriefing]()},
	{"PendingSkill", reflect.TypeFor[skillcurator.PendingSkill]()},
	{"GatewayRule", reflect.TypeFor[gateway.RuleView]()},
	{"GatewayAuditRow", reflect.TypeFor[gateway.AuditRowView]()},
	{"GatewayStatus", reflect.TypeFor[GatewayStatusView]()},
	{"GatewayEgressModeResponse", reflect.TypeFor[GatewayEgressModeView]()},
	{"ModuleStatus", reflect.TypeFor[ModuleStatus]()},
	{"SystemStatusResponse", reflect.TypeFor[SystemStatusResponse]()},
	{"LogEntry", reflect.TypeFor[logging.Entry]()},
	{"AgentTerminal", reflect.TypeFor[AgentTerminal]()},
	{"ProblemCause", reflect.TypeFor[problemCause]()},
	{"Problem", reflect.TypeFor[problem]()},
}

func populateContractSpec(spec *huma.OpenAPI) {
	if spec.Components == nil {
		spec.Components = &huma.Components{}
	}
	if spec.Components.Schemas == nil {
		spec.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	}
	reg := spec.Components.Schemas
	for _, entry := range contractSchemas {
		_ = reg.Schema(entry.typ, true, entry.name)
	}

	// Publish every registered server error code from apperr.All() as a typed
	// OpenAPI enum so clients (UI, Brain) stay in lockstep with Go.
	codes := apperr.All()
	enumVals := make([]any, 0, len(codes))
	ids := make([]string, 0, len(codes))
	for _, c := range codes {
		ids = append(ids, c.ID())
	}
	sort.Strings(ids)
	for _, id := range ids {
		enumVals = append(enumVals, id)
	}
	reg.Map()["ServerErrorCode"] = &huma.Schema{
		Type:        huma.TypeString,
		Description: "Registered orchestrator RFC 9457 error code (OR-*-*).",
		Enum:        enumVals,
	}
	if p := reg.Map()["Problem"]; p != nil && p.Properties != nil {
		p.Properties["code"] = &huma.Schema{Ref: "#/components/schemas/ServerErrorCode"}
	}

	errResp := &huma.Response{
		Description: "RFC 9457 error problem",
		Content: map[string]*huma.MediaType{
			"application/problem+json": {
				Schema: &huma.Schema{Ref: "#/components/schemas/Problem"},
			},
		},
	}

	addOp := func(id, method, path, summary string, req *huma.RequestBody, okResp *huma.Response) {
		spec.AddOperation(&huma.Operation{
			OperationID: id,
			Method:      method,
			Path:        path,
			Summary:     summary,
			RequestBody: req,
			Responses: map[string]*huma.Response{
				"200":     okResp,
				"default": errResp,
			},
		})
	}

	addOp("getHealthz", http.MethodGet, "/healthz", "Orchestrator liveness probe", nil, &huma.Response{Description: "Healthy"})
	addOp("listSessions", http.MethodGet, "/api/v1/sessions", "List pentest sessions", nil, jsonRefArrayResponse("SessionSummary"))
	addOp("getSession", http.MethodGet, "/api/v1/sessions/{id}", "Get session summary", nil, jsonRefResponse("SessionSummary"))
	addOp("listMessages", http.MethodGet, "/api/v1/sessions/{id}/messages", "List persisted chat messages", nil, jsonRefArrayResponse("ServerChatMessage"))
	addOp("listAudit", http.MethodGet, "/api/v1/sessions/{sessionID}/audit", "List session audit events", nil, jsonRefArrayResponse("AuditEvent"))
	addOp("listTargets", http.MethodGet, "/api/v1/sessions/{sessionID}/targets", "List session targets", nil, jsonRefArrayResponse("Target"))
	addOp("listFindings", http.MethodGet, "/api/v1/sessions/{sessionID}/findings", "List session findings", nil, jsonRefArrayResponse("Finding"))
	addOp("listAssets", http.MethodGet, "/api/v1/sessions/{sessionID}/assets", "List session asset tree", nil, jsonRefArrayResponse("AssetTree"))
	addOp("createAsset", http.MethodPost, "/api/v1/sessions/{sessionID}/assets", "Create asset node", jsonRefRequest("AssetNode"), jsonRefResponse("AssetNode"))
	addOp("listScopeRules", http.MethodGet, "/api/v1/sessions/{sessionID}/scope-rules", "List program scope rules", nil, jsonRefArrayResponse("ScopeRule"))
	addOp("classifyScope", http.MethodPost, "/api/v1/sessions/{sessionID}/scope-rules/classify", "Classify target against program scope", nil, jsonRefResponse("ScopeVerdict"))
	addOp("listActivity", http.MethodGet, "/api/v1/sessions/{sessionID}/activity", "List task activity events", nil, jsonRefArrayResponse("ActivityEvent"))
	addOp("listContext", http.MethodGet, "/api/v1/sessions/{sessionID}/context", "List persistent memory entries", nil, jsonRefArrayResponse("PersistentContext"))
	addOp("listTactics", http.MethodGet, "/api/v1/tactics", "List learned procedural tactics", nil, jsonRefArrayResponse("Tactic"))
	addOp("listSkills", http.MethodGet, "/api/v1/skills", "List available skill playbooks", nil, jsonRefArrayResponse("SkillInfo"))
	addOp("listPendingSkills", http.MethodGet, "/api/v1/skills/pending", "List curator-drafted pending skills", nil, jsonRefArrayResponse("PendingSkill"))
	addOp("getOperatorBriefing", http.MethodGet, "/api/v1/operator/briefing", "Get operator briefing", nil, jsonRefResponse("OperatorBriefing"))
	addOp("getAgentCapabilities", http.MethodGet, "/api/v1/agent/capabilities", "Active agent runtime capabilities", nil, jsonRefResponse("AgentCapabilities"))
	addOp("listAgentDelegations", http.MethodGet, "/api/v1/agent/delegations", "List active and recent specialist delegations", nil, jsonRefArrayResponse("AgentDelegationRun"))
	addOp("listDecisions", http.MethodGet, "/api/v1/sessions/{sessionID}/decisions", "List pending operator decisions", nil, jsonRefArrayResponse("Decision"))
	addOp("resolveDecision", http.MethodPost, "/api/v1/decisions/{id}", "Resolve an operator decision", jsonRefRequest("ResolveDecisionRequest"), jsonRefResponse("ResolveDecisionResult"))
	addOp("listExecutions", http.MethodGet, "/api/v1/sessions/{sessionID}/executions", "List command executions", nil, jsonRefArrayResponse("ExecutionRecord"))
	addOp("getExecution", http.MethodGet, "/api/v1/executions/{id}", "Get execution record", nil, jsonRefResponse("ExecutionRecord"))
	addOp("getGatewayStatus", http.MethodGet, "/api/v1/gateway/status", "Get gateway daemon status", nil, jsonRefResponse("GatewayStatus"))
	addOp("listGatewayRules", http.MethodGet, "/api/v1/gateway/rules", "List active gateway policy rules", nil, jsonRefArrayResponse("GatewayRule"))
	addOp("listGatewayAudit", http.MethodGet, "/api/v1/gateway/audit", "List gateway audit rows", nil, jsonRefArrayResponse("GatewayAuditRow"))
	addOp("getGatewayEgressMode", http.MethodGet, "/api/v1/gateway/egress-mode", "Get gateway egress mode", nil, jsonRefResponse("GatewayEgressModeResponse"))
	addOp("getProxyStatus", http.MethodGet, "/api/v1/proxy/status", "Get proxy bridge status", nil, jsonRefResponse("ProxyStatus"))
	addOp("getSystemStatus", http.MethodGet, "/api/v1/system/status", "Aggregated system module health status", nil, jsonRefResponse("SystemStatusResponse"))
	addOp("getSystemLogs", http.MethodGet, "/api/v1/system/logs", "Stream orchestrator structured logs", nil, jsonRefArrayResponse("LogEntry"))
	addOp("postChat", http.MethodPost, "/api/v1/chat", "Send chat turn to conductor", nil, jsonRefResponse("ChatResponse"))
	addOp("listAgentTerminals", http.MethodGet, "/api/v1/agent-terminals", "List active agent tmux terminals", nil, jsonRefArrayResponse("AgentTerminal"))
	addOp("getTask", http.MethodGet, "/api/v1/tasks/{id}", "Get agent task", nil, jsonRefResponse("AgentTask"))
	addOp("listTasks", http.MethodGet, "/api/v1/sessions/{sessionID}/tasks", "List session agent tasks", nil, jsonRefArrayResponse("AgentTask"))
	addOp("getStreamEvents", http.MethodGet, "/ws/events", "WebSocket event stream schema reference", nil, jsonRefResponse("ChatStreamEvent"))
}

func jsonRefResponse(schemaName string) *huma.Response {
	return &huma.Response{
		Description: "OK",
		Content: map[string]*huma.MediaType{
			"application/json": {
				Schema: &huma.Schema{Ref: "#/components/schemas/" + schemaName},
			},
		},
	}
}

func jsonRefArrayResponse(schemaName string) *huma.Response {
	return &huma.Response{
		Description: "OK",
		Content: map[string]*huma.MediaType{
			"application/json": {
				Schema: &huma.Schema{
					Type:  huma.TypeArray,
					Items: &huma.Schema{Ref: "#/components/schemas/" + schemaName},
				},
			},
		},
	}
}

func jsonRefRequest(schemaName string) *huma.RequestBody {
	return &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{
			"application/json": {
				Schema: &huma.Schema{Ref: "#/components/schemas/" + schemaName},
			},
		},
	}
}
