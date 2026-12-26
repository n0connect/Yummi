import type { GatewayStatus } from '../../entities/types'
import type { EventConnectionState } from '../chat/useChatStream'

export type TrustState = 'trusted' | 'recovering' | 'attention' | 'offline'

export function deriveTrustState(
  events: EventConnectionState,
  gateway: Pick<GatewayStatus, 'status' | 'rules_active' | 'policy_kernel_consistent'> | null,
): TrustState {
  if (!gateway || gateway.status !== 'connected') return 'offline'
  if (!gateway.rules_active || !gateway.policy_kernel_consistent) return 'attention'
  if (events !== 'live') return 'recovering'
  return 'trusted'
}

export type TrustProblem = 'gatewayUnreachable' | 'rulesInactive' | 'policyMismatch' | 'eventsDown' | 'agentUnknown'

/** What the backend has said about the agent so far. */
export type AgentKnowledge = 'loading' | 'known' | 'failed'

export type TrustReport = { state: TrustState | 'checking'; problems: TrustProblem[] }

/**
 * The state shown to the operator, with every reason against it. It is "trusted"
 * only when nothing is wrong and nothing is still unknown.
 */
export function trustReport(
  events: EventConnectionState,
  gateway: Parameters<typeof deriveTrustState>[1],
  agent: AgentKnowledge,
): TrustReport {
  const problems: TrustProblem[] = []
  if (gateway && gateway.status !== 'connected') problems.push('gatewayUnreachable')
  else if (gateway) {
    if (!gateway.rules_active) problems.push('rulesInactive')
    if (!gateway.policy_kernel_consistent) problems.push('policyMismatch')
  }
  if (events === 'recovering' || events === 'stale') problems.push('eventsDown')
  if (agent === 'failed') problems.push('agentUnknown')

  if (problems.includes('gatewayUnreachable')) return { state: 'offline', problems }
  if (problems.some(problem => problem !== 'eventsDown')) return { state: 'attention', problems }
  if (problems.length > 0) return { state: 'recovering', problems }
  const pending = !gateway || events === 'connecting' || agent === 'loading'
  return { state: pending ? 'checking' : deriveTrustState(events, gateway), problems }
}
