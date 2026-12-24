import { useEffect, useState, useCallback } from 'react'
import type { GatewayRule, GatewayAuditRow, GatewayStatus, GatewayEgressMode, GatewayEgressModeResponse } from '../../entities/types'
import { fetchJSON, sendJSON } from '../../shared/api/http'
import { logger } from '../../shared/logging/logger'

const POLL_MS = 5_000

export function useGatewayStatus() {
  const [gateway, setGateway] = useState<GatewayStatus | null>(null)
  const refresh = useCallback(async () => {
    try {
      const status = await fetchJSON<GatewayStatus>('/api/v1/gateway/status')
      if (status) setGateway(status)
    } catch (err) {
      logger.failure('read gateway status', err, 'warn')
      setGateway({ status: 'disconnected', level: 0, rules_active: false, policy_kernel_consistent: false, enforcement_generation: 0 })
    }
  }, [])
  usePolling(refresh)
  return { gateway, refresh }
}

// usePolling runs refresh once, then every intervalMs, cleaning up on
// unmount — the exact "call refresh + setInterval + clearInterval" shape
// every hook below previously duplicated.
function usePolling(refresh: () => void, intervalMs = POLL_MS): void {
  useEffect(() => {
    refresh()
    const id = setInterval(refresh, intervalMs)
    return () => clearInterval(id)
  }, [refresh, intervalMs])
}

export function useGatewayRules() {
  const [rules, setRules] = useState<GatewayRule[]>([])
  const [status, setStatus] = useState<GatewayStatus['status']>('not_configured')

  const refresh = useCallback(async () => {
    try {
      const data = await fetchJSON<{ rules?: GatewayRule[]; status?: GatewayStatus['status'] }>('/api/v1/gateway/rules')
      setRules(data?.rules ?? [])
      setStatus(data?.status ?? 'connected')
    } catch (err) {
      logger.failure('list gateway rules', err, 'warn')
      setStatus('disconnected')
    }
  }, [])

  usePolling(refresh)

  return { rules, status, refresh }
}

export function useGatewayAudit(limit = 50) {
  const [rows, setRows] = useState<GatewayAuditRow[]>([])
  const [chainVerified, setChainVerified] = useState(false)

  const refresh = useCallback(async () => {
    try {
      const data = await fetchJSON<{ rows?: GatewayAuditRow[]; chain_verified?: boolean }>(
        `/api/v1/gateway/audit?limit=${limit}`)
      setRows(data?.rows ?? [])
      setChainVerified(Boolean(data?.chain_verified))
    } catch (err) {
      // The last known rows stay; the rules hook shows the connection state.
      logger.failure('read gateway audit log', err, 'warn')
    }
  }, [limit])

  usePolling(refresh)

  return { rows, chainVerified, refresh }
}

export function useEgressMode() {
  const [mode, setModeState] = useState<GatewayEgressMode>('block_all')
  const [status, setStatus] = useState<GatewayEgressModeResponse['status']>('not_configured')

  const refresh = useCallback(async () => {
    try {
      const data = await fetchJSON<GatewayEgressModeResponse>('/api/v1/gateway/egress-mode')
      if (data?.mode) setModeState(data.mode)
      setStatus(data?.status ?? 'connected')
    } catch (err) {
      logger.failure('read egress mode', err, 'warn')
      setStatus('unreachable')
    }
  }, [])

  const setMode = useCallback(async (m: GatewayEgressMode) => {
    await setEgressMode(m)
    setModeState(m) // optimistic
    await refresh()
  }, [refresh])

  usePolling(refresh)

  return { mode, status, setMode }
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
  const [allow, setAllow] = useState<string[]>([])
  const [block, setBlock] = useState<string[]>([])
  const [status, setStatus] = useState<GatewayStatus['status']>('not_configured')

  const apply = useCallback((data: HostnamePolicy) => {
    setAllow(data.allow ?? [])
    setBlock(data.block ?? [])
    setStatus((data.status as GatewayStatus['status']) ?? 'connected')
  }, [])

  const refresh = useCallback(async () => {
    try {
      apply((await fetchJSON<HostnamePolicy>('/api/v1/gateway/hostname-policy')) ?? {})
    } catch (err) {
      logger.failure('read hostname policy', err, 'warn')
      setStatus('disconnected')
    }
  }, [apply])

  // add/remove return the updated lists, so apply them directly (no refetch).
  const add = useCallback(async (list: HostnameList, pattern: string) => {
    apply(await editHostnameRule('POST', list, pattern))
  }, [apply])
  const remove = useCallback(async (list: HostnameList, pattern: string) => {
    apply(await editHostnameRule('DELETE', list, pattern))
  }, [apply])

  usePolling(refresh)

  return { allow, block, status, add, remove }
}

async function editHostnameRule(
  method: 'POST' | 'DELETE', list: HostnameList, pattern: string
): Promise<HostnamePolicy> {
  return (await sendJSON<HostnamePolicy>(method, '/api/v1/gateway/hostname-policy', { list, pattern })) ?? {}
}
