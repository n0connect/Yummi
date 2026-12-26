import { useQuery } from '@tanstack/react-query'
import type { SystemStatusResponse } from '../../entities/types'
import { fetchJSON } from '../../shared/api/http'
import { logger } from '../../shared/logging/logger'

const POLL_MS = 10_000

export function useSystemStatus(): SystemStatusResponse | null {
  const { data } = useQuery({
    queryKey: ['system', 'status'],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<SystemStatusResponse>('/api/v1/system/status', { signal })
      } catch (err) {
        logger.tolerate('read system status')(err)
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  return data ?? null
}
