import { useCallback, useRef } from 'react'
import type { AgentTask, ExecutionRecord } from '../../entities/types'
import { describeError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import { chatApi, type ChatResponse } from './chatApi'
import { feedbackPrompt } from './feedbackPrompt'
import type { useChatTurn } from './useChatTurn'
import type { AppendMessage } from './useThread'

// Breaks retry loops: after this many results in a row were sent back to the model
// without a word from the operator, the operator has to say something.
const MAX_AUTO_FEEDBACK = 3
const MAX_TITLE = 40

type UseConversationInput = {
  sessionID: string
  isCurrent: (sid: string) => boolean
  append: AppendMessage
  runTurn: ReturnType<typeof useChatTurn>['run']
  onDecisionsChanged: () => void
  trackTask: (task: AgentTask) => void
  onSessionChange: (sessionID: string) => void
  onSessionsChanged: () => void
}

/** What is said to the conductor: the operator's messages and results of commands. */
export function useConversation({
  sessionID, isCurrent, append, runTurn, onDecisionsChanged, trackTask, onSessionChange, onSessionsChanged
}: UseConversationInput) {
  // Marks a fresh session that takes its name from the first message.
  const needsTitle = useRef(false)
  const feedbackCount = useRef(0)
  const analyzed = useRef(new Set<string>())

  const reset = useCallback(() => {
    feedbackCount.current = 0
    analyzed.current = new Set()
  }, [])

  // Creates a stored session. Without a server the ad-hoc bucket still works.
  const startSession = useCallback(async () => {
    try {
      const session = await chatApi.createSession(t('assistant.newSessionDefaultName'))
      needsTitle.current = true
      onSessionChange(session.id)
      onSessionsChanged()
    } catch (err) {
      logger.failure('create session', err)
      needsTitle.current = false
      onSessionChange('default')
    }
  }, [onSessionChange, onSessionsChanged])

  const nameSession = useCallback((sid: string, text: string, forceFromEmpty = false) => {
    if ((!needsTitle.current && !forceFromEmpty) || sid === 'default') return
    needsTitle.current = false
    // Collapse whitespace/newlines and strip characters outside the server's
    // session-name allowlist so auto-titling never silently 400s on prompts
    // containing markdown, brackets, or multi-line input.
    const cleaned = text
      .replace(/\s+/g, ' ')
      .replace(/[^\p{L}\p{N}\p{M}\s_.,:;!?'"()…@%+#/=-]/gu, '')
      .trim()
    if (!cleaned) return
    const title = cleaned.length > MAX_TITLE ? `${cleaned.slice(0, MAX_TITLE).trimEnd()}…` : cleaned
    chatApi.renameSession(sid, title).then(onSessionsChanged).catch(logger.tolerate('name session'))
  }, [onSessionsChanged])

  const showTask = useCallback(async (sid: string, taskID: string) => {
    try {
      const task = await chatApi.task(taskID)
      if (!isCurrent(sid)) return
      trackTask(task)
      append({ role: 'task', content: task.goal, taskID })
    } catch (err) {
      logger.failure('fetch new task', err)
      if (isCurrent(sid)) {
        append({ role: 'system', content: `${t('assistant.taskStatusFetchFailed')} ${describeError(err)}` })
      }
    }
  }, [isCurrent, append, trackTask])

  const send = useCallback(async (text: string, isFresh = false) => {
    const sid = sessionID
    feedbackCount.current = 0
    append({ role: 'user', content: text })
    nameSession(sid, text, isFresh)
    await runTurn(text, {
      failureText: 'assistant.connectionError',
      onReply: async (response: ChatResponse) => {
        if (response.session_id && response.session_id !== sid) onSessionChange(response.session_id)
        const reply = response.data?.message ?? response.reply ?? t('assistant.noReplyReceived')
        append({ role: 'assistant', content: reply })
        if (response.data?.task_id) await showTask(sid, response.data.task_id)
        else if (response.data?.proposals?.length) onDecisionsChanged()
        return reply.length
      }
    })
  }, [sessionID, append, nameSession, runTurn, onSessionChange, showTask, onDecisionsChanged])

  /**
   * Feeds the result of an approved command back to the conductor, success or
   * failure, so that it can react. Each execution once; a canceled one was the
   * operator's decision, and the agent loop reads its own results itself.
   */
  const analyze = useCallback(async (record: ExecutionRecord) => {
    if (record.status === 'canceled' || record.mode !== 'assistant_loop' || analyzed.current.has(record.id)) return
    analyzed.current.add(record.id)
    feedbackCount.current += 1
    if (feedbackCount.current > MAX_AUTO_FEEDBACK) {
      append({ role: 'system', content: t('assistant.autoLimitExceeded') })
      return
    }
    await runTurn(feedbackPrompt(record), {
      fromFeedback: true,
      failureText: 'assistant.analysisFailed',
      onReply: response => {
        const reply = response.data?.message ?? response.reply ?? ''
        if (reply) append({ role: 'assistant', content: reply })
        if (response.data?.proposals?.length) onDecisionsChanged()
        return reply.length
      }
    })
  }, [append, runTurn, onDecisionsChanged])

  return { reset, startSession, send, analyze }
}
