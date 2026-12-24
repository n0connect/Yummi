import type { AgentTask, ChatProposal, ExecutionRecord } from '../../entities/types'
import { fetchJSON, sendJSON } from '../../shared/api/http'
import type { ApprovalMode } from './ContextBar'

// The requests of the assistant panel, one function per route.

export type ChatResponse = {
  reply?: string
  session_id?: string
  turn_id?: string
  approval_required_count?: number
  data?: {
    intent?: string
    message?: string
    proposals?: ChatProposal[]
    execution?: ExecutionRecord
    confidence?: number
    task_id?: string
    task_goal?: string
  }
}

export type ChatTurn = {
  message: string
  session_id: string
  turn_id: string
  from_feedback?: true
}

export const chatApi = {
  send: (turn: ChatTurn, signal: AbortSignal) => sendJSON<ChatResponse>('POST', '/api/v1/chat', turn, signal),
  approveProposal: (sessionID: string, proposalID: string) =>
    sendJSON('POST', '/api/v1/chat/approve', { session_id: sessionID, proposal_id: proposalID }),

  createSession: (name: string) => sendJSON<{ id: string }>('POST', '/api/v1/sessions', { name }),
  renameSession: (sessionID: string, name: string) => sendJSON('PATCH', `/api/v1/sessions/${sessionID}`, { name }),

  tasks: (sessionID: string) => fetchJSON<AgentTask[]>(`/api/v1/sessions/${sessionID}/tasks`),
  task: (taskID: string) => fetchJSON<AgentTask>(`/api/v1/tasks/${taskID}`),
  stopTask: (taskID: string) => sendJSON('POST', `/api/v1/tasks/${taskID}/stop`),
  resumeTask: (taskID: string, message: string) => sendJSON('POST', `/api/v1/tasks/${taskID}/start`, { message }),
  decideTask: (taskID: string, proposalID: string, approved: boolean, reason: string) =>
    sendJSON('POST', `/api/v1/tasks/${taskID}/approve`, { proposal_id: proposalID, approved, reason }),
  autoApproveTask: (taskID: string, enable: boolean) =>
    sendJSON('POST', `/api/v1/tasks/${taskID}/auto-approve`, { enable }),

  executions: (sessionID: string, limit: number) =>
    fetchJSON<ExecutionRecord[]>(`/api/v1/sessions/${sessionID}/executions?limit=${limit}`),
  cancelExecution: (executionID: string) =>
    sendJSON<ExecutionRecord>('POST', `/api/v1/executions/${executionID}/cancel`),
  resolveEgress: (executionID: string, approved: boolean) =>
    sendJSON('POST', `/api/v1/executions/${executionID}/resolve-egress`, { approved }),
  resolveThreat: (executionID: string, approved: boolean) =>
    sendJSON('POST', `/api/v1/executions/${executionID}/resolve-threat`, { approved }),

  approvalMode: () => fetchJSON<{ mode: ApprovalMode }>('/api/v1/agent/mode'),
  setApprovalMode: (mode: ApprovalMode) => sendJSON('POST', '/api/v1/agent/mode', { mode }),
  capabilities: () => fetchJSON<{ context_window?: number }>('/api/v1/agent/capabilities'),
  webSearch: () => fetchJSON<{ enabled?: unknown }>('/api/v1/system/web-search'),
  setWebSearch: (enabled: boolean) =>
    sendJSON<{ enabled?: unknown }>('POST', '/api/v1/system/web-search', { enabled })
}
