import { useCallback } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { GatewayRule, GatewayAuditRow, GatewayStatus, GatewayEgressMode, GatewayEgressModeResponse } from '../../entities/types'
import { fetchJSON, sendJSON } from '../../shared/api/http'
import { logger } from '../../shared/logging/logger'

const POLL_MS = 5_000

const DISCONNECTED_GATEWAY: GatewayStatus = {
  status: 'disconnected',
  level: 0,
  rules_active: false,
  policy_kernel_consistent: false,
  enforcement_generation: 0,
}

export function useGatewayStatus() {
  const { data, refetch } = useQuery({
    queryKey: ['gateway', 'status'],
    queryFn: async ({ signal }): Promise<GatewayStatus> => {
      try {
        const status = await fetchJSON<GatewayStatus>('/api/v1/gateway/status', { signal })
        return status ?? DISCONNECTED_GATEWAY
      } catch (err) {
        logger.failure('read gateway status', err, 'warn')
        return DISCONNECTED_GATEWAY
      }
    },
    refetchInterval: POLL_MS,
  })

  const refresh = useCallback(async () => {
    await refetch()
  }, [refetch])

  return { gateway: data ?? null, refresh }
}

type RulesResponse = { rules?: GatewayRule[]; status?: GatewayStatus['status'] }

export function useGatewayRules() {
  const { data, isError, refetch } = useQuery({
    queryKey: ['gateway', 'rules'],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<RulesResponse>('/api/v1/gateway/rules', { signal })
      } catch (err) {
        logger.failure('list gateway rules', err, 'warn')
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  const refresh = useCallback(async () => {
    await refetch()
  }, [refetch])

  const status: GatewayStatus['status'] = isError
    ? 'disconnected'
    : (data ? (data.status ?? 'connected') : 'not_configured')

  return { rules: data?.rules ?? [], status, refresh }
}

type AuditResponse = { rows?: GatewayAuditRow[]; chain_verified?: boolean }

export function useGatewayAudit(limit = 50) {
  const { data, refetch } = useQuery({
    queryKey: ['gateway', 'audit', limit],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<AuditResponse>(`/api/v1/gateway/audit?limit=${limit}`, { signal })
      } catch (err) {
        // The last known rows stay; the rules hook shows the connection state.
        logger.failure('read gateway audit log', err, 'warn')
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  const refresh = useCallback(async () => {
    await refetch()
  }, [refetch])

  return {
    rows: data?.rows ?? [],
    chainVerified: Boolean(data?.chain_verified),
    refresh,
  }
}

export function useEgressMode() {
  const queryClient = useQueryClient()
  const { data, isError, refetch } = useQuery({
    queryKey: ['gateway', 'egress-mode'],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<GatewayEgressModeResponse>('/api/v1/gateway/egress-mode', { signal })
      } catch (err) {
        logger.failure('read egress mode', err, 'warn')
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  const setMode = useCallback(async (m: GatewayEgressMode) => {
    await setEgressMode(m)
    queryClient.setQueryData<GatewayEgressModeResponse>(['gateway', 'egress-mode'], prev => ({
      ...(prev ?? { status: 'connected' }),
      mode: m,
    }))
    await refetch()
  }, [queryClient, refetch])

  const status: GatewayEgressModeResponse['status'] = isError
    ? 'unreachable'
    : (data ? (data.status ?? 'connected') : 'not_configured')

  return { mode: data?.mode ?? 'block_all', status, setMode }
}

export async function setEgressMode(mode: GatewayEgressMode): Promise<void> {
  await sendJSON('POST', '/api/v1/gateway/egress-mode', { mode })
}

export async function addGatewayRule(network: string, ttlSecs: number, reason: string): Promise<void> {
  await sendJSON('POST', '/api/v1/gateway/rules', { network, ttl_secs: ttlSecs, reason })
}

export async function removeGatewayRule(id: string): Promise<void> {
  await sendJSON('DELETE', `/api/v1/gateway/rules/${encodeURIComponent(id)}`)
}

// ─── Hostname policy ──────────────────────────────────────────────────────────

export type HostnameList = 'allow' | 'block'

type HostnamePolicy = { allow?: string[]; block?: string[]; status?: string }

export function useHostnamePolicy() {
  const queryClient = useQueryClient()
  const { data, isError } = useQuery({
    queryKey: ['gateway', 'hostname-policy'],
    queryFn: async ({ signal }) => {
      try {
        return (await fetchJSON<HostnamePolicy>('/api/v1/gateway/hostname-policy', { signal })) ?? {}
      } catch (err) {
        logger.failure('read hostname policy', err, 'warn')
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  // add/remove return the updated lists, so apply them directly (no refetch).
  const add = useCallback(async (list: HostnameList, pattern: string) => {
    const updated = await editHostnameRule('POST', list, pattern)
    queryClient.setQueryData<HostnamePolicy>(['gateway', 'hostname-policy'], updated)
  }, [queryClient])

  const remove = useCallback(async (list: HostnameList, pattern: string) => {
    const updated = await editHostnameRule('DELETE', list, pattern)
    queryClient.setQueryData<HostnamePolicy>(['gateway', 'hostname-policy'], updated)
  }, [queryClient])

  const status: GatewayStatus['status'] = isError
    ? 'disconnected'
    : (data ? ((data.status as GatewayStatus['status']) ?? 'connected') : 'not_configured')

  return { allow: data?.allow ?? [], block: data?.block ?? [], status, add, remove }
}

async function editHostnameRule(
  method: 'POST' | 'DELETE', list: HostnameList, pattern: string
): Promise<HostnamePolicy> {
  return (await sendJSON<HostnamePolicy>(method, '/api/v1/gateway/hostname-policy', { list, pattern })) ?? {}
}
