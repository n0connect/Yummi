// API entity types derived from the orchestrator's authoritative Huma OpenAPI
// 3.1 specification (ui/openapi.json → ./api.generated.ts).
// Regenerate via: `make _gen-openapi` (or `npm run gen:api`).
import type { components } from './api.generated'

type Schemas = components['schemas']

// Helper to keep Go's nullable JSON arrays ergonomic in UI components while
// preserving every field of the generated OpenAPI schema.
type NonNullField<T, K extends keyof T> = Omit<T, K> & {
  [P in K]: NonNullable<T[P]>
}

export type ServerErrorCode = Schemas['ServerErrorCode']

export type ChatProposal = Partial<Schemas['ChatProposal']>

export type ChatStreamEvent = Schemas['ChatStreamEvent']

export type ExecutionRecord = Omit<
  Schemas['ExecutionRecord'],
  'proposal_id' | 'mode' | 'created_at' | 'updated_at'
> & {
  proposal_id?: string
  mode?: string
  created_at?: number
  updated_at?: number
}

// ─── Session + persisted chat ────────────────────────────────────────────────

export type SessionSummary = Omit<
  Schemas['SessionSummary'],
  'created_at' | 'updated_at' | 'status' | 'gateway_level'
> & {
  created_at?: number
  updated_at?: number
  status?: string
  gateway_level?: number
}

export type ServerChatMessage = Omit<Schemas['ServerChatMessage'], 'created_at'> & {
  created_at?: number
}

// ─── Agent Task types ────────────────────────────────────────────────────────

export type TaskStatus =
  | 'planning'
  | 'planned'
  | 'running'
  | 'awaiting_approval'
  | 'paused'
  | 'completed'
  | 'failed'
  | 'stopped'
  | 'interrupted'
  | string

export type PlanStep = Schemas['PlanStep']

type FindingRecord = Schemas['FindingRecord']

export type AgentTask = Omit<
  Schemas['AgentTask'],
  | 'plan'
  | 'findings'
  | 'finding_records'
  | 'pending_threat_rules'
  | 'created_at'
  | 'updated_at'
> & {
  plan?: PlanStep[]
  findings?: string[]
  finding_records?: FindingRecord[]
  pending_threat_rules?: string[]
  created_at?: number
  updated_at?: number
}

// ─── Unified Operator Decision ───────────────────────────────────────────────

type DecisionKind =
  | 'command'
  | 'output_release'
  | 'egress'
  | 'question'
  | 'step_budget'

export type Decision = Omit<
  Schemas['Decision'],
  'kind' | 'choices' | 'threat_rules'
> & {
  kind: DecisionKind
  choices: Schemas['DecisionChoice'][]
  threat_rules?: string[]
}

export type AgentCapabilities = NonNullField<Schemas['AgentCapabilities'], 'roles'>

export type AgentDelegationRun = Omit<
  Schemas['AgentDelegationRun'],
  'started_at' | 'subgoal'
> & {
  started_at?: number
  subgoal?: string
}

// ─── TRACE / observability types ─────────────────────────────────────────────

export type ActivityKind =
  | 'plan'
  | 'command'
  | 'command_result'
  | 'memory_recalled'
  | 'skill_applied'
  | 'skill_suggested'
  | 'handoff_started'
  | 'handoff_completed'
  | 'finding'
  | 'context_saved'
  | 'context_rejected'
  | 'ask'
  | 'finish'

export type ActivityEvent = Omit<Schemas['ActivityEvent'], 'kind'> & {
  kind: ActivityKind
  detail?: string
}

export type Target = Omit<Schemas['Target'], 'notes' | 'created_at'> & {
  notes?: string
  created_at?: number
}

export type AssetTree = Omit<Schemas['AssetTree'], 'children' | 'updated_at'> & {
  updated_at?: number
  children?: AssetTree[]
}

export type ReportFormat = 'hackerone' | 'bugcrowd' | 'executive' | 'json'

export type ProxyStatus = NonNullField<
  Schemas['ProxyStatus'],
  'supported_protocols' | 'supported_sources'
>

export type ScopeRuleKind = 'include' | 'exclude'

export type ScopeRule = Omit<Schemas['ScopeRule'], 'kind'> & {
  kind: ScopeRuleKind
}

export type ScopeVerdict = Schemas['ScopeVerdict']

export type Finding = Omit<
  Schemas['Finding'],
  'description' | 'evidence' | 'source' | 'created_at'
> & {
  description?: string
  evidence?: string
  source?: 'manual' | 'agent' | 'subagent' | string
  created_at?: number
}

export type Tactic = Omit<Schemas['Tactic'], 'context_tags'> & {
  context_tags?: string[]
}

export type PersistentContext = Omit<Schemas['PersistentContext'], 'origin'> & {
  origin?: string
}

export type SkillInfo = Omit<
  Schemas['SkillInfo'],
  'description' | 'digest' | 'knowledge' | 'provenance' | 'references' | 'tools' | 'triggers' | 'version'
> & {
  description?: string
  digest?: string
  knowledge?: string
  provenance?: Schemas['Provenance']
  references?: string[]
  tools?: string[]
  triggers?: string[]
  version?: string
}

export type OperatorBriefing = Omit<
  Schemas['OperatorBriefing'],
  'skills' | 'tactics' | 'findings'
> & {
  skills: SkillInfo[]
  tactics: Tactic[]
  findings: Finding[]
}

export type PendingSkill = Schemas['PendingSkill']

// ─── Gateway types ───────────────────────────────────────────────────────────

export type GatewayRule = Omit<Schemas['GatewayRule'], 'action' | 'source'> & {
  action: 'allow' | 'block'
  source: 'config' | 'agent' | 'manual'
}

export type GatewayAuditRow = Schemas['GatewayAuditRow']

export type GatewayStatus = Omit<Schemas['GatewayStatus'], 'status'> & {
  status: 'connected' | 'disconnected' | 'not_configured'
}

export type GatewayEgressMode =
  | 'block_all'
  | 'block_except_rules'
  | 'allow_all'
  | 'ask'
  | 'block'
  | 'allow'

export type GatewayEgressModeResponse = {
  mode: GatewayEgressMode
  status: 'connected' | 'unreachable' | 'not_configured'
}

// ─── System Status & Log types ───────────────────────────────────────────────

export type ModuleStatus = Schemas['ModuleStatus']

export type SystemStatusResponse = NonNullField<Schemas['SystemStatusResponse'], 'modules'>

export type LogLevel = 'DEBUG' | 'INFO' | 'WARN' | 'ERROR' | string

export type LogEntry = Omit<Schemas['LogEntry'], 'level'> & {
  level: LogLevel
  src?: string
}
