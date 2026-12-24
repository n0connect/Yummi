import { useCallback, useState } from 'react'
import type { ExecutionRecord } from '../../entities/types'
import { describeError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import { chatApi } from './chatApi'
import type { AppendMessage } from './useThread'

const without = (records: ExecutionRecord[], id: string) => records.filter(record => record.id !== id)
const RESYNC_LIMIT = 100

type UseExecutionHoldsInput = {
  sessionID: string
  isCurrent: (sid: string) => boolean
  append: AppendMessage
}

/**
 * Commands that wait for the operator: `egress` for a target the gateway has not
 * been told to allow (Ask mode), `threat` for finished output that matched the
 * content scanner and must not reach the model before the operator releases it.
 */
export function useExecutionHolds({ sessionID, isCurrent, append }: UseExecutionHoldsInput) {
  const [egress, setEgress] = useState<ExecutionRecord[]>([])
  const [threat, setThreat] = useState<ExecutionRecord[]>([])

  const hydrate = useCallback((executions: ExecutionRecord[]) => {
    setEgress(executions.filter(record => record.status === 'awaiting_egress_approval'))
    setThreat(executions.filter(record => record.status === 'awaiting_threat_approval'))
  }, [])

  const reset = useCallback(() => hydrate([]), [hydrate])

  // Holds are otherwise known only from live events. Without this, a command held
  // across a tab switch, a reload or a dropped socket would have no way back onto
  // the screen although it is still waiting on the server.
  const resync = useCallback((sid: string) => {
    chatApi.executions(sid, RESYNC_LIMIT)
      .then(executions => { if (isCurrent(sid)) hydrate(executions ?? []) })
      .catch(logger.tolerate('resync held commands'))
  }, [isCurrent, hydrate])

  /** Takes a held command in; false when the record is not a held one. */
  const hold = useCallback((record: ExecutionRecord): boolean => {
    const setHeld = record.status === 'awaiting_egress_approval' ? setEgress
      : record.status === 'awaiting_threat_approval' ? setThreat
        : null
    setHeld?.(prev => [...without(prev, record.id), record])
    return setHeld !== null
  }, [])

  const release = useCallback((executionID: string) => {
    setEgress(prev => without(prev, executionID))
    setThreat(prev => without(prev, executionID))
  }, [])

  // The card stays until the server has acknowledged the decision.
  const resolve = useCallback(async (
    record: ExecutionRecord,
    request: Promise<unknown>,
    doneText: string,
    failureText: string
  ) => {
    const sid = sessionID // the conversation this hold belongs to
    try {
      await request
    } catch (err) {
      if (isCurrent(sid)) append({ role: 'system', content: `${failureText} ${describeError(err)}` })
      throw err
    }
    if (!isCurrent(sid)) return
    release(record.id)
    append({ role: 'system', content: doneText })
  }, [sessionID, isCurrent, append, release])

  const resolveEgress = useCallback((record: ExecutionRecord, approved: boolean) => {
    const outcome = approved ? t('assistant.egressApprovedBefore') : t('assistant.egressDeniedBefore')
    return resolve(record, chatApi.resolveEgress(record.id, approved),
      `${outcome}${record.egress_target ?? record.command}`, t('assistant.egressDecisionFailed'))
  }, [resolve])

  const resolveThreat = useCallback((record: ExecutionRecord, approved: boolean) =>
    resolve(record, chatApi.resolveThreat(record.id, approved),
      approved ? t('assistant.threatApproved') : t('assistant.threatDenied'),
      t('assistant.threatDecisionFailed')), [resolve])

  return { egress, threat, hydrate, reset, resync, hold, release, resolveEgress, resolveThreat }
}
