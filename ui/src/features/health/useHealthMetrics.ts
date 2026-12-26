import { useQuery } from '@tanstack/react-query'
import { fetchJSON } from '../../shared/api/http'
import { logger } from '../../shared/logging/logger'

export type MetricSample = {
  ts: number
  heap_mb: number
  goroutines: number
  ollama_lat_ms: number
  sandbox_up: boolean
  gateway_up: boolean
  ollama_up: boolean
}

export type HealthMetricsResponse = {
  samples: MetricSample[]
  window: string
  interval: number
}

const POLL_MS = 5_000

export function useHealthMetrics(window: string = '5m'): HealthMetricsResponse | null {
  const { data } = useQuery({
    queryKey: ['system', 'health-metrics', window],
    queryFn: async ({ signal }) => {
      try {
        return await fetchJSON<HealthMetricsResponse>(
          `/api/v1/system/health-metrics?window=${encodeURIComponent(window)}`,
          { signal }
        )
      } catch (err) {
        logger.failure('read health metrics', err, 'warn')
        throw err
      }
    },
    refetchInterval: POLL_MS,
  })

  return data ?? null
}
