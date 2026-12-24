import { useCallback, useEffect, useState } from 'react'
import type { ActivityEvent, AgentTask, ExecutionRecord, ServerChatMessage } from '../../entities/types'
import { fetchJSON } from '../../shared/api/http'
import { logger } from '../../shared/logging/logger'
import type { SessionHistory } from './hydrateThread'

const HISTORY_LIMIT = 1000

type UseSessionHistoryInput = {
  sessionID: string
  /** Clears what belongs to the session shown before; `sid` is the one to come. */
  onReset: (sid: string) => void
  onLoaded: (history: SessionHistory) => void
}

/**
 * Loads a session's stored history when it becomes the current one. The "default"
 * bucket has none: its thread lives in sessionStorage.
 */
export function useSessionHistory({ sessionID, onReset, onLoaded }: UseSessionHistoryInput) {
  const [loading, setLoading] = useState(false)
  // Shown as a banner with a retry. An empty thread would look like a new session.
  const [failed, setFailed] = useState(false)

  const load = useCallback((sid: string) => {
    const controller = new AbortController()
    const { signal } = controller
    // Before the network round-trip, not after it: otherwise a proposal of the
    // previous session stays live meanwhile, and in auto mode it would be approved
    // under the new session's id.
    onReset(sid)
    setFailed(false)
    setLoading(sid !== 'default')
    if (sid === 'default') return controller

    const stored = <T,>(part: string) =>
      fetchJSON<T[]>(`/api/v1/sessions/${sid}/${part}`, { signal }).then(items => items ?? [])
    // Activity, executions and tasks are additions: an older server may not have
    // them, and that must never keep the conversation from showing.
    const optional = <T,>(part: string) =>
      stored<T>(part).catch(err => {
        logger.failure(`load ${part}`, err, 'warn')
        return [] as T[]
      })
    Promise.all([
      stored<ServerChatMessage>(`messages?limit=${HISTORY_LIMIT}`),
      optional<ActivityEvent>(`activity?limit=${HISTORY_LIMIT}`),
      optional<ExecutionRecord>(`executions?limit=${HISTORY_LIMIT}`),
      optional<AgentTask>('tasks')
    ])
      .then(([rows, activities, executions, tasks]) => {
        if (!signal.aborted) onLoaded({ rows, activities, executions, tasks })
      })
      .catch(err => {
        if (signal.aborted) return
        logger.failure('load history', err)
        setFailed(true)
      })
      .finally(() => {
        if (!signal.aborted) setLoading(false)
      })
    return controller
  }, [onReset, onLoaded])

  useEffect(() => {
    const controller = load(sessionID)
    return () => controller.abort()
  }, [sessionID, load])

  return { loading, failed, reload: useCallback(() => { load(sessionID) }, [load, sessionID]) }
}
