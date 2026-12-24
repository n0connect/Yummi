import { useEffect, useState } from 'react'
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
  const [data, setData] = useState<HealthMetricsResponse | null>(null)

  useEffect(() => {
    let cancelled = false

    async function poll() {
      try {
        const metrics = await fetchJSON<HealthMetricsResponse>(`/api/v1/system/health-metrics?window=${window}`)
        if (metrics && !cancelled) setData(metrics)
      } catch (err) {
        logger.failure('read health metrics', err, 'warn') // the last value stays
      }
    }

    poll()
    const id = setInterval(poll, POLL_MS)
    return () => {
      cancelled = true
      clearInterval(id)
    }
  }, [window])

  return data
}
