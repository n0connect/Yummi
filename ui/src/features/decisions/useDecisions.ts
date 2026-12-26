import { useCallback, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { Decision } from '../../entities/types'
import { fetchJSON, sendJSON } from '../../shared/api/http'
import { describeError } from '../../shared/errors/errors'
import type { Notify } from '../../shared/components/Toast'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import type { AppendMessage } from '../assistant/useThread'

type ResolveArgs = {
  decision: Decision
  choice: string
  reason?: string
}

type ResolveResponse = {
  id: string
  kind: string
  session_id: string
  choice: string
  resolved: boolean
}

const decisionsKey = (sessionID: string) => ['decisions', sessionID] as const
const EMPTY_DECISIONS: Decision[] = []

type UseDecisionsInput = {
  sessionID: string
  isCurrent: (sid: string) => boolean
  append: AppendMessage
  onResolved?: () => void
  /** For passing notes, which do not belong in the thread. */
  notify: Notify
}

/**
 * Single source of truth for every pending operator decision in the active
 * session (chat proposals, task command/output gates, egress holds, questions,
 * and step budgets). Backed by GET /api/v1/sessions/{id}/decisions and
 * POST /api/v1/decisions/{id} so reloads and reconnects always restore pending
 * decisions from the server.
 */
export function useDecisions({ sessionID, isCurrent, append, onResolved, notify }: UseDecisionsInput) {
  const queryClient = useQueryClient()
  const [error, setError] = useState<string | null>(null)
  const [selectedID, setSelectedID] = useState<string | null>(null)

  const query = useQuery<Decision[]>({
    queryKey: decisionsKey(sessionID),
    queryFn: async () => {
      const list = await fetchJSON<Decision[]>(`/api/v1/sessions/${encodeURIComponent(sessionID)}/decisions`)
      return Array.isArray(list) ? list : []
    },
    refetchOnWindowFocus: false,
  })

  const refresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: decisionsKey(sessionID) })
  }, [queryClient, sessionID])

  const mutation = useMutation<ResolveResponse, Error, ResolveArgs>({
    mutationFn: ({ decision, choice, reason }) =>
      sendJSON<ResolveResponse>('POST', `/api/v1/decisions/${encodeURIComponent(decision.id)}`, {
        session_id: decision.session_id || sessionID,
        choice,
        reason: reason?.trim() || undefined,
      }),
    onSuccess: (_data, { decision, choice }) => {
      const sid = decision.session_id || sessionID
      queryClient.setQueryData<Decision[]>(decisionsKey(sid), prev =>
        (prev ?? []).filter(item => item.id !== decision.id)
      )
      void queryClient.invalidateQueries({ queryKey: decisionsKey(sid) })
      if (!isCurrent(sid)) return
      setError(null)
      if (decision.kind === 'command' && choice === 'approve' && !decision.task_id) {
        append({ role: 'system', content: `${t('assistant.commandExecutedBefore')}${decision.subject}` })
      } else if (decision.kind === 'egress') {
        const prefix = choice === 'approve' ? t('assistant.egressApprovedBefore') : t('assistant.egressDeniedBefore')
        append({ role: 'system', content: `${prefix}${decision.target ?? decision.subject}` })
      } else if (decision.kind === 'output_release' && !decision.task_id) {
        append({ role: 'system', content: choice === 'approve' ? t('assistant.threatApproved') : t('assistant.threatDenied') })
      } else if (choice === 'deny') {
        append({ role: 'system', content: t('decision.rejectedNote') })
      }
      onResolved?.()
    },
    onError: (err, { decision }) => {
      const sid = decision.session_id || sessionID
      logger.failure('resolve decision', err)
      if (!isCurrent(sid)) return
      const msg = `${t('decision.resolveFailed')} ${describeError(err)}`
      setError(msg)
      append({ role: 'system', content: msg })
      void queryClient.invalidateQueries({ queryKey: decisionsKey(sid) })
    },
  })

  const resolve = useCallback(async (decision: Decision, choice: string, reason?: string) => {
    setError(null)
    try {
      await mutation.mutateAsync({ decision, choice, reason })
    } catch {
      // Already surfaced via onError.
    }
  }, [mutation])

  const copy = useCallback((decision: Decision) => {
    const text = decision.subject || decision.target || ''
    if (!text) return
    navigator.clipboard.writeText(text)
      .then(() => notify(t('assistant.copiedToClipboard')))
      .catch(err => {
        logger.failure('copy command', err, 'warn')
        append({ role: 'system', content: t('assistant.copyFailed') })
      })
  }, [append, notify])

  const items = query.data ?? EMPTY_DECISIONS
  const foundIdx = selectedID ? items.findIndex(item => item.id === selectedID) : -1
  const index = foundIdx >= 0 ? foundIdx : 0
  const current = items[index] ?? null

  const prev = useCallback(() => {
    if (index <= 0) return
    const target = items[index - 1]
    if (target) setSelectedID(target.id)
  }, [index, items])

  const next = useCallback(() => {
    if (index >= items.length - 1) return
    const target = items[index + 1]
    if (target) setSelectedID(target.id)
  }, [index, items])

  return {
    items,
    index,
    current,
    count: items.length,
    prev,
    next,
    resolving: mutation.isPending,
    error,
    clearError: useCallback(() => setError(null), []),
    resolve,
    copy,
    refresh,
  }
}

export type DecisionsState = ReturnType<typeof useDecisions>
