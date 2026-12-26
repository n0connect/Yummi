import { useCallback, useRef, useState } from 'react'
import type { ChatStreamEvent } from '../../entities/types'
import { describeError, isAbort } from '../../shared/errors/errors'
import { t, type StringKey } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import { acceptsTurnStream } from '../chat/turns'
import { chatApi, type ChatResponse } from './chatApi'
import type { AppendMessage } from './useThread'

// ≈4 chars per token (BPE average, the estimate ContextBar uses too): /api/v1/chat
// returns no real token count.
const estimateTokens = (chars: number): number => Math.round(chars / 4)

/** exact: the provider counted the tokens; otherwise they are estimated from the text. */
export type TurnStatus = { kind: 'done' | 'stopped' | 'error'; tokens: number; exact: boolean }

type TurnOptions = {
  /** The message is the result of a command, not something the operator typed. */
  fromFeedback?: boolean
  /** What the thread says when the turn fails. */
  failureText: StringKey
  /**
   * Shows the reply and returns its length. Not called when the operator has left
   * the session: the turn is saved on the server and appears when they return.
   */
  onReply: (response: ChatResponse) => number | Promise<number>
}

type UseChatTurnInput = {
  sessionID: string
  isCurrent: (sid: string) => boolean
  append: AppendMessage
}

/** One request to the conductor at a time: its progress, its end and how to stop it. */
export function useChatTurn({ sessionID, isCurrent, append }: UseChatTurnInput) {
  const [isLoading, setIsLoading] = useState(false)
  // Display tokens of the reply so far. null = nothing in progress, '' = started
  // but no token yet (typing indicator). The REST response is what counts; it
  // replaces this text whether or not all tokens ever arrived.
  const [streamingText, setStreamingText] = useState<string | null>(null)
  // How the last turn ended. isLoading only says that a request is in flight.
  const [status, setStatus] = useState<TurnStatus | null>(null)
  // The size of the conversation as the model last counted it; null: not reported.
  const [contextTokens, setContextTokens] = useState<number | null>(null)
  const turnID = useRef<string | null>(null)
  const controller = useRef<AbortController | null>(null)

  // Session switch: the old request no longer clears these itself, because its
  // session is not the current one any more.
  const reset = useCallback(() => {
    setIsLoading(false)
    setStreamingText(null)
    setStatus(null)
    setContextTokens(null)
    turnID.current = null
  }, [])

  const run = useCallback(async (message: string, { fromFeedback, failureText, onReply }: TurnOptions) => {
    const sid = sessionID // the conversation this turn belongs to
    const id = crypto.randomUUID()
    const abort = new AbortController()
    turnID.current = id
    controller.current = abort
    setIsLoading(true)
    setStatus(null)
    setStreamingText('')
    let chars = fromFeedback ? message.length : 0
    const end = (kind: TurnStatus['kind'], counted?: number) =>
      setStatus({ kind, tokens: counted ?? estimateTokens(chars), exact: counted !== undefined })
    try {
      const response = await chatApi.send(
        { message, session_id: sid, turn_id: id, ...(fromFeedback && { from_feedback: true as const }) },
        abort.signal
      )
      if (!isCurrent(sid)) return
      const usage = response?.usage
      if (usage) setContextTokens(usage.input_tokens)
      chars = message.length + (await onReply(response ?? {}))
      if (isCurrent(sid)) end('done', usage?.output_tokens)
    } catch (err) {
      logger.failure('chat turn', err)
      if (!isCurrent(sid)) return
      const stopped = isAbort(err)
      append({
        role: 'system',
        content: stopped ? t('assistant.responseStopped') : `${t(failureText)} ${describeError(err)}`
      })
      end(stopped ? 'stopped' : 'error')
    } finally {
      if (isCurrent(sid)) {
        setIsLoading(false)
        setStreamingText(null)
        if (turnID.current === id) turnID.current = null
        if (controller.current === abort) controller.current = null
      }
    }
  }, [sessionID, isCurrent, append])

  const stop = useCallback(() => controller.current?.abort(), [])

  const onStream = useCallback((event: ChatStreamEvent) => {
    if (event.done || !event.delta || !acceptsTurnStream(event, sessionID, turnID.current)) return
    setStreamingText(prev => (prev ?? '') + event.delta)
  }, [sessionID])

  return { isLoading, setIsLoading, streamingText, status, contextTokens, reset, run, stop, onStream }
}
