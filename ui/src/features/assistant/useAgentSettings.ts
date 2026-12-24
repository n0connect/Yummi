import { useCallback, useEffect, useRef, useState } from 'react'
import { describeError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import { chatApi } from './chatApi'
import type { ApprovalMode } from './ContextBar'
import { loadApprovalMode, saveApprovalMode } from './messageStorage'
import type { AppendMessage } from './useThread'

/** The approval mode of the agent. The server decides; localStorage is a cache. */
export function useApprovalMode(append: AppendMessage) {
  const [mode, setMode] = useState<ApprovalMode>(loadApprovalMode)

  const apply = useCallback((next: ApprovalMode) => {
    setMode(next)
    saveApprovalMode(next)
  }, [])

  useEffect(() => {
    chatApi.approvalMode()
      .then(res => { if (res?.mode === 'auto' || res?.mode === 'ask_permission') apply(res.mode) })
      .catch(logger.tolerate('read approval mode'))
  }, [apply])

  const change = useCallback(async (next: ApprovalMode) => {
    const previous = mode
    apply(next)
    try {
      await chatApi.setApprovalMode(next)
    } catch (err) {
      logger.failure('change approval mode', err)
      apply(previous)
      append({ role: 'system', content: `${t('assistant.modeChangeFailed')} ${describeError(err)}` })
    }
  }, [mode, apply, append])

  return { mode, change }
}

/** The context window the backend resolved; null leaves ContextBar on its default. */
export function useContextWindow(): number | null {
  const [size, setSize] = useState<number | null>(null)
  useEffect(() => {
    chatApi.capabilities()
      .then(res => { if (res?.context_window && res.context_window > 0) setSize(res.context_window) })
      .catch(logger.tolerate('read agent capabilities'))
  }, [])
  return size
}

/** The operator's switch for web research. Shows what the server last confirmed. */
export function useWebSearch(append: AppendMessage) {
  const [enabled, setEnabled] = useState(false)
  const [updating, setUpdating] = useState(false)
  const busy = useRef(false)

  const accept = useCallback((state?: { enabled?: unknown }) => {
    if (typeof state?.enabled === 'boolean') setEnabled(state.enabled)
  }, [])

  useEffect(() => {
    chatApi.webSearch().then(accept).catch(logger.tolerate('read web search state'))
  }, [accept])

  const toggle = useCallback(async () => {
    if (busy.current) return
    busy.current = true
    setUpdating(true)
    try {
      accept(await chatApi.setWebSearch(!enabled))
    } catch (err) {
      logger.failure('switch web search', err)
      append({ role: 'system', content: describeError(err) })
    } finally {
      busy.current = false
      setUpdating(false)
    }
  }, [enabled, accept, append])

  return { enabled, updating, toggle }
}

export type WebSearch = ReturnType<typeof useWebSearch>
