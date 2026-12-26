import { useCallback, useMemo } from 'react'
import { useQueries, useQueryClient } from '@tanstack/react-query'
import type {
  ActivityEvent, AgentCapabilities, AssetTree, Finding, PersistentContext, SkillInfo, Tactic, Target,
} from '../../entities/types'
import { fetchJSON } from '../../shared/api/http'
import { useChatStream } from '../chat/useChatStream'
import { AppError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { readStored } from '../../shared/lib/storage'
import { logger } from '../../shared/logging/logger'

// resolveSessionID reads the session the AGENT chat is bound to (same key the
// assistant persists), so TRACE shows the engagement the operator is running.
export function resolveSessionID(): string {
  return readStored('yummi:chat:sessionId', () => sessionStorage) ?? 'default'
}

export type TraceData = {
  activity: ActivityEvent[]
  findings: Finding[]
  targets: Target[]
  assets: AssetTree[]
  tactics: Tactic[]
  context: PersistentContext[]
  skills: SkillInfo[]
  roles: string[]
  capabilities: AgentCapabilities | null
  loading: boolean
  errors: string[]
  refresh: () => void
}

async function fetchTraceSection<T>(key: string, url: string, fallback: T, signal?: AbortSignal): Promise<T> {
  try {
    const data = await fetchJSON<T>(url, { signal })
    if (data === undefined) throw new AppError('UI-NET-003', url)
    return data ?? fallback
  } catch (err) {
    logger.failure(`load ${key}`, err)
    throw err
  }
}

const SECTION_KEYS = [
  'activity',
  'findings',
  'targets',
  'assets',
  'tactics',
  'context',
  'skills',
  'roles',
  'capabilities',
] as const

// useTraceData backfills the world model from the read APIs and keeps the live
// activity trace updated from the agent.activity websocket stream.
export function useTraceData(sessionID: string): TraceData {
  const sid = sessionID || 'default'
  const queryClient = useQueryClient()

  const labels: Record<(typeof SECTION_KEYS)[number], string> = useMemo(() => ({
    activity: t('trace.sectionActivity'),
    findings: t('trace.sectionFindings'),
    targets: t('trace.sectionAssets'),
    assets: t('trace.sectionAssets'),
    tactics: t('trace.sectionTactics'),
    context: t('trace.sectionContext'),
    skills: t('trace.sectionSkills'),
    roles: t('trace.sectionRoles'),
    capabilities: t('trace.sectionCapabilities'),
  }), [])

  const results = useQueries({
    queries: [
      { queryKey: ['trace', 'activity', sid], queryFn: ({ signal }) => fetchTraceSection<ActivityEvent[]>('activity', `/api/v1/sessions/${sid}/activity`, [], signal) },
      { queryKey: ['trace', 'findings', sid], queryFn: ({ signal }) => fetchTraceSection<Finding[]>('findings', `/api/v1/sessions/${sid}/findings`, [], signal) },
      { queryKey: ['trace', 'targets', sid], queryFn: ({ signal }) => fetchTraceSection<Target[]>('targets', `/api/v1/sessions/${sid}/targets`, [], signal) },
      { queryKey: ['trace', 'assets', sid], queryFn: ({ signal }) => fetchTraceSection<AssetTree[]>('assets', `/api/v1/sessions/${sid}/assets?format=tree`, [], signal) },
      { queryKey: ['trace', 'tactics'], queryFn: ({ signal }) => fetchTraceSection<Tactic[]>('tactics', '/api/v1/tactics', [], signal) },
      { queryKey: ['trace', 'context', sid], queryFn: ({ signal }) => fetchTraceSection<PersistentContext[]>('context', `/api/v1/sessions/${sid}/context`, [], signal) },
      { queryKey: ['trace', 'skills'], queryFn: ({ signal }) => fetchTraceSection<SkillInfo[]>('skills', '/api/v1/skills', [], signal) },
      { queryKey: ['trace', 'roles'], queryFn: ({ signal }) => fetchTraceSection<string[]>('roles', '/api/v1/agent/roles', [], signal) },
      { queryKey: ['trace', 'capabilities'], queryFn: ({ signal }) => fetchTraceSection<AgentCapabilities | null>('capabilities', '/api/v1/agent/capabilities', null, signal) },
    ],
  })

  const refresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['trace'] })
  }, [queryClient])

  // Live: append streamed activity for this session; refetch tactics/context on
  // events that change the world model so those panels stay current.
  const onActivity = useCallback((ev: ActivityEvent) => {
    if (ev.session_id !== sid) return
    queryClient.setQueryData<ActivityEvent[]>(['trace', 'activity', sid], prev => {
      const list = prev ?? []
      return list.some(item => item.id === ev.id) ? list : [...list, ev].slice(-1000)
    })
    if (ev.kind === 'finding') {
      void queryClient.invalidateQueries({ queryKey: ['trace', 'findings', ev.session_id] })
    }
    if (ev.kind === 'command_result') {
      void queryClient.invalidateQueries({ queryKey: ['trace', 'tactics'] })
      void queryClient.invalidateQueries({ queryKey: ['trace', 'assets', ev.session_id] })
    }
    if (ev.kind === 'context_saved') {
      void queryClient.invalidateQueries({ queryKey: ['trace', 'context', ev.session_id] })
    }
  }, [sid, queryClient])

  // Ordered replay covers ordinary reconnects. refresh() is reserved for the
  // explicit resync signal emitted when the bounded server window was lost.
  useChatStream({ sessionID: sid, onActivity, onReconnect: refresh })

  const loading = results.some(r => r.isLoading)
  const errors = useMemo(() => {
    const failed = SECTION_KEYS.filter((_, i) => results[i].isError)
    return [...new Set(failed.map(key => labels[key]))]
  }, [results, labels])

  return {
    activity: (results[0].data as ActivityEvent[] | undefined) ?? [],
    findings: (results[1].data as Finding[] | undefined) ?? [],
    targets: (results[2].data as Target[] | undefined) ?? [],
    assets: (results[3].data as AssetTree[] | undefined) ?? [],
    tactics: (results[4].data as Tactic[] | undefined) ?? [],
    context: (results[5].data as PersistentContext[] | undefined) ?? [],
    skills: (results[6].data as SkillInfo[] | undefined) ?? [],
    roles: (results[7].data as string[] | undefined) ?? [],
    capabilities: (results[8].data as AgentCapabilities | null | undefined) ?? null,
    refresh,
    loading,
    errors,
  }
}
