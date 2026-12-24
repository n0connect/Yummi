import { useCallback, useEffect, useRef, useState } from 'react'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'

/** Runs the operator's decisions one at a time per item, and shows that one failed. */
export function useOperatorActions(sessionID: string, isCurrent: (sid: string) => boolean) {
  const locks = useRef(new Set<string>())
  const [busy, setBusy] = useState<Record<string, boolean>>({})
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    setError(null)
    setBusy({})
  }, [sessionID])

  /** Rejects when the action fails, for a control that has a state of its own. */
  const perform = useCallback(async (key: string, action: () => Promise<unknown>) => {
    const sid = sessionID
    const lock = `${sid}:${key}`
    if (locks.current.has(lock)) return // a double click is one decision
    locks.current.add(lock)
    setBusy(prev => ({ ...prev, [lock]: true }))
    setError(null)
    try {
      await action()
    } catch (err) {
      logger.failure('operator decision', err)
      if (isCurrent(sid)) setError(t('assistant.operatorActionFailed'))
      throw err
    } finally {
      locks.current.delete(lock)
      if (isCurrent(sid)) setBusy(prev => ({ ...prev, [lock]: false }))
    }
  }, [sessionID, isCurrent])

  /** For a plain button: the failure is already on screen when this ends. */
  const run = useCallback((key: string, action: () => Promise<unknown>) => {
    perform(key, action).catch(() => undefined) // logged and shown by perform
  }, [perform])

  return {
    error,
    clearError: useCallback(() => setError(null), []),
    isBusy: (key: string) => Boolean(busy[`${sessionID}:${key}`]),
    perform,
    run
  }
}
