import { useCallback, useId, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { NavLink } from 'react-router-dom'
import type { AgentCapabilities, AgentDelegationRun } from '../../entities/types'
import { fetchJSON } from '../../shared/api/http'
import { t } from '../../shared/i18n/strings'
import { useChatStream, type EventConnectionState } from '../chat/useChatStream'
import { useGatewayStatus } from '../gateway/useGatewayData'
import { Button } from '../../shared/components/Button'
import { trustReport, type AgentKnowledge, type TrustReport } from './operatorTrust'
import './OperatorStatus.css'
import { logger } from '../../shared/logging/logger'

const POLL_MS = 5_000
const DOT: Record<TrustReport['state'], string> = {
  trusted: 'dot-ok', checking: 'dot-dim', recovering: 'dot-warn', attention: 'dot-warn', offline: 'dot-err'
}
const readableCapability = (value: string) => value.replace(/_/g, ' ')

export function OperatorStatus(): JSX.Element {
  const queryClient = useQueryClient()
  const [events, setEvents] = useState<EventConnectionState>('connecting')
  const { gateway } = useGatewayStatus()

  const { data: caps = null, isError: capsFailed } = useQuery({
    queryKey: ['agent', 'capabilities'],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<AgentCapabilities>('/api/v1/agent/capabilities', { signal })
      } catch (err) {
        logger.tolerate('read agent capabilities')(err)
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  const { data: delegations = [], isError: delegationsFailed } = useQuery({
    queryKey: ['agent', 'delegations'],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<AgentDelegationRun[]>('/api/v1/agent/delegations', { signal })
      } catch (err) {
        logger.tolerate('list delegations')(err)
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  const refresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['gateway', 'status'] })
    void queryClient.invalidateQueries({ queryKey: ['agent', 'capabilities'] })
    void queryClient.invalidateQueries({ queryKey: ['agent', 'delegations'] })
  }, [queryClient])

  useChatStream({ onConnectionState: setEvents, onReconnect: refresh })
  const agent: AgentKnowledge = capsFailed || delegationsFailed ? 'failed' : caps ? 'known' : 'loading'
  const { state, problems } = trustReport(events, gateway, agent)
  const activeDelegations = useMemo(() => delegations.filter(run => run.status === 'running').length, [delegations])

  // A problem opens the details by itself. The operator's choice to close or open
  // them holds until the reasons change.
  const reasons = problems.join()
  const [choice, setChoice] = useState<{ reasons: string; open: boolean } | null>(null)
  const open = choice?.reasons === reasons ? choice.open : problems.length > 0
  const toggleRef = useRef<HTMLButtonElement>(null)
  const panelId = useId()
  const label = t(`trustRail.state.${state}`)

  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'Escape' || !open) return
    setChoice({ reasons, open: false })
    toggleRef.current?.focus()
  }

  return (
    <aside className={`trust trust-${state}`} aria-label={t('trustRail.ariaLabel')} onKeyDown={onKeyDown}>
      <Button
        ref={toggleRef}
        kind="plain"
        className="trust-toggle"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => setChoice({ reasons, open: !open })}
      >
        <span className={`dot ${DOT[state]}`} aria-hidden="true" />
        {label}
      </Button>
      <span className="sr-only" role="status" aria-live="polite">
        {[label, ...problems.map(problem => t(`trustRail.problem.${problem}`))].join('. ')}
      </span>
      <div id={panelId} className="trust-panel" hidden={!open}>
        {problems.length > 0 && (
          <ul className="trust-problems">
            {problems.map(problem => <li key={problem}>{t(`trustRail.problem.${problem}`)}</li>)}
          </ul>
        )}
        <div className="trust-fact">
          <span className="trust-key">{t('trustRail.events')}</span>
          <span>{t(`trustRail.events.${events}`)}</span>
        </div>
        <NavLink className="trust-fact trust-link" to="/trace">
          <span className="trust-key">{t('trustRail.agent')}</span>
          <span>{caps ? `${caps.backend} · ${readableCapability(caps.recovery_model)}` : t('trustRail.unavailable')}</span>
        </NavLink>
        <NavLink className="trust-fact trust-link" to="/gateway">
          <span className="trust-key">{t('trustRail.gateway')}</span>
          <span>{gateway?.policy_kernel_consistent ? `${t('trustRail.synced')} · g${gateway.enforcement_generation}` : t('trustRail.notSynced')}</span>
        </NavLink>
        <div className="trust-fact">
          <span className="trust-key">{t('trustRail.knowledge')}</span>
          <span>{caps ? `${caps.memory_enabled ? t('trustRail.memoryOn') : t('trustRail.memoryOff')} · ${caps.skill_count} ${t('trustRail.skills')}` : t('trustRail.unavailable')}</span>
        </div>
        <div className="trust-fact">
          <span className="trust-key">{t('trustRail.subAgents')}</span>
          <span>{caps && !delegationsFailed ? `${activeDelegations}/${caps.max_concurrent_sub_agents}` : t('trustRail.unavailable')}</span>
        </div>
      </div>
    </aside>
  )
}
