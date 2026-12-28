import { useCallback, useRef, useState } from 'react'
import type { ActivityEvent, AgentTask, ExecutionRecord } from '../../entities/types'
import { presentActivity } from '../../shared/lib/activityPresentation'
import { sanitizeOperatorText } from '../../shared/lib/operatorText'
import { executionMessage, hydrateThread, summaryMessage, type SessionHistory } from './hydrateThread'
import { LIVE_OUTPUT_CAP } from './MessageRenderers'
import { capMessageContent, loadDefaultMessages, nextId } from './messageStorage'
import type { Message } from './messageTypes'

type NewMessage = Omit<Message, 'id' | 'timestamp'>
export type AppendMessage = (msg: NewMessage) => void

/** The message thread: what was said, the execution cards and their live output. */
export function useThread() {
  const [messages, setMessages] = useState<Message[]>(loadDefaultMessages)
  // Accordion of execution cards: one is open at a time, by default the most
  // recently dispatched command. Tracked by id, so it survives reordering; a
  // click on another card moves it.
  const [openExecutionID, setOpenExecutionID] = useState<string | null>(null)
  // Output of running commands as it arrives (WS "execution.output"), by
  // execution id. A display aid only: the terminal record supersedes it, and a
  // dropped socket just freezes the view at its last chunk.
  const [liveOutputs, setLiveOutputs] = useState<Record<string, string>>({})
  // Ids already on screen, kept OUTSIDE React state so that membership can be
  // checked and updated synchronously. A flag set inside a setMessages updater is
  // not reliable right after the call: React runs updaters at render time.
  const knownExecutions = useRef(new Set<string>())
  // Activity events already turned into a line of narration; a WS replay of the
  // same event must not post it twice.
  const narrated = useRef(new Set<string>())

  /** Without messages, the thread stays on screen until the next one is loaded. */
  const reset = useCallback((initial?: Message[]) => {
    if (initial) setMessages(initial)
    setOpenExecutionID(null)
    setLiveOutputs({})
    knownExecutions.current = new Set()
    narrated.current = new Set()
  }, [])

  const hydrate = useCallback((history: SessionHistory) => {
    const thread = hydrateThread(history)
    setMessages(thread)
    knownExecutions.current = new Set(history.executions.map(record => record.id))
    narrated.current = new Set(thread.flatMap(msg => (msg.activity ? [msg.activity.id] : [])))
    const lastExecutionID = [...thread].reverse().find(msg => msg.role === 'execution')?.execution?.id ?? null
    setOpenExecutionID(lastExecutionID)
  }, [])

  const append = useCallback<AppendMessage>(msg => {
    const content = msg.role === 'assistant' ? sanitizeOperatorText(msg.content) : capMessageContent(msg.content)
    setMessages(prev => [...prev, { ...msg, content, id: nextId(), timestamp: new Date().toISOString() }])
  }, [])

  // One execution gets one card. Later lifecycle events replace its data in place,
  // so queued → running → output reads as one operation. Only a genuinely new
  // execution takes over the open card: a status update must not reopen a card the
  // operator (or a newer command) has moved away from.
  const upsertExecution = useCallback((record: ExecutionRecord) => {
    const isNew = !knownExecutions.current.has(record.id)
    knownExecutions.current.add(record.id)
    setMessages(prev => {
      const at = prev.findIndex(msg => msg.role === 'execution' && msg.execution?.id === record.id)
      if (at < 0) return [...prev, executionMessage(record, new Date().toISOString())]
      const next = [...prev]
      next[at] = { ...prev[at], execution: record, content: record.output || record.error || prev[at].content }
      return next
    })
    if (isNew) setOpenExecutionID(record.id)
  }, [])

  const upsertSummary = useCallback((task: AgentTask) => {
    const message = summaryMessage(task)
    setMessages(prev => {
      const at = prev.findIndex(
        msg => msg.id === message.id || (msg.role === 'task_summary' && msg.taskID === task.id)
      )
      return at < 0 ? [...prev, message] : prev.map((msg, index) => (index === at ? message : msg))
    })
  }, [])

  // Shows the rationale of a command as something the agent says, in the thread
  // itself and not only in the task card's log. presentActivity applies the same
  // safe-summary rules as there: never Detail, never raw target output.
  const narrate = useCallback((event: ActivityEvent) => {
    if (event.kind !== 'command' || narrated.current.has(event.id)) return
    narrated.current.add(event.id)
    const { summary } = presentActivity(event)
    if (summary) append({ role: 'assistant', content: summary })
  }, [append])

  const appendOutput = useCallback((record: ExecutionRecord) => {
    setLiveOutputs(prev => ({
      ...prev,
      [record.id]: ((prev[record.id] ?? '') + (record.output_chunk ?? '')).slice(-LIVE_OUTPUT_CAP)
    }))
  }, [])

  const dropOutput = useCallback((executionID: string) => {
    setLiveOutputs(prev => {
      if (!(executionID in prev)) return prev
      const { [executionID]: _finished, ...rest } = prev
      return rest
    })
  }, [])

  return {
    messages, openExecutionID, setOpenExecutionID, liveOutputs,
    reset, hydrate, append, upsertExecution, upsertSummary, narrate, appendOutput, dropOutput
  }
}
