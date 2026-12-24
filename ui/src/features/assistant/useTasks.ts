import { useCallback, useRef, useState } from 'react'
import type { ActivityEvent, AgentTask } from '../../entities/types'
import { describeError } from '../../shared/errors/errors'
import { t } from '../../shared/i18n/strings'
import { sanitizeOperatorText } from '../../shared/lib/operatorText'
import { logger } from '../../shared/logging/logger'
import { chatApi } from './chatApi'
import { TERMINAL } from './messageStorage'
import type { AppendMessage } from './useThread'

const MAX_ACTIVITIES = 80

const byID = (tasks: AgentTask[]): Record<string, AgentTask> =>
  Object.fromEntries(tasks.map(task => [task.id, task]))

const findLive = (tasks: AgentTask[]): AgentTask | null =>
  tasks.find(task => !TERMINAL.has(task.status) && !task.parent_task_id) ?? null

type UseTasksInput = {
  sessionID: string
  isCurrent: (sid: string) => boolean
  append: AppendMessage
  showSummary: (task: AgentTask) => void
}

/** The agent tasks of the session: their state, activity and operator commands. */
export function useTasks({ sessionID, isCurrent, append, showSummary }: UseTasksInput) {
  // The task the operator is watching.
  const [activeTask, setActiveTask] = useState<AgentTask | null>(null)
  // Every task seen, specialists included (they carry parent_task_id). A finished
  // task stays an inspectable part of the thread.
  const [snapshots, setSnapshots] = useState<Record<string, AgentTask>>({})
  const [activities, setActivities] = useState<Record<string, ActivityEvent[]>>({})
  const activeRef = useRef(activeTask)
  activeRef.current = activeTask

  const reset = useCallback(() => {
    setActiveTask(null)
    setSnapshots({})
    setActivities({})
  }, [])

  const hydrate = useCallback((tasks: AgentTask[], events: ActivityEvent[]) => {
    setSnapshots(prev => ({ ...prev, ...byID(tasks) }))
    const live = findLive(tasks)
    if (live) setActiveTask(live)
    const grouped: Record<string, ActivityEvent[]> = {}
    for (const event of events) (grouped[event.task_id] ??= []).push(event)
    setActivities(grouped)
  }, [])

  // Task state otherwise comes only from live events about tasks this client
  // already knows. After a session switch or a dropped socket it has to be asked
  // for, or a task (possibly waiting for an approval) would stay invisible. The
  // "default" bucket is no exception: its tasks are real rows on the server.
  const resync = useCallback((sid: string) => {
    chatApi.tasks(sid).then(tasks => {
      if (!isCurrent(sid)) return
      setSnapshots(prev => ({ ...prev, ...byID(tasks ?? []) }))
      setActiveTask(findLive(tasks ?? []))
    }).catch(logger.tolerate('resync tasks'))
  }, [isCurrent])

  const track = useCallback((task: AgentTask) => {
    setActiveTask(task)
    setSnapshots(prev => ({ ...prev, [task.id]: task }))
  }, [])

  const dismiss = useCallback((taskID: string) => {
    setSnapshots(prev => {
      const { [taskID]: _dismissed, ...rest } = prev
      return rest
    })
    setActiveTask(prev => (prev?.id === taskID ? null : prev))
  }, [])

  // The snapshot is enough for a specialist's task: its parent's card shows it.
  const onTask = useCallback((task: AgentTask) => {
    setSnapshots(prev => ({ ...prev, [task.id]: task }))
    if (task.id !== activeRef.current?.id) return
    setActiveTask(task)
    if (TERMINAL.has(task.status)) showSummary(task)
    if (task.status === 'paused' && task.question) {
      const question = sanitizeOperatorText(task.question, t('assistant.defaultOperatorQuestion'))
      append({ role: 'system', content: `${t('assistant.operatorQuestionPrefix')}${question}` })
    }
  }, [append, showSummary])

  const onActivity = useCallback((event: ActivityEvent) => {
    setActivities(prev => {
      const known = prev[event.task_id] ?? []
      if (known.some(item => item.id === event.id)) return prev
      return { ...prev, [event.task_id]: [...known, event].slice(-MAX_ACTIVITIES) }
    })
  }, [])

  // Tells the operator in the thread that a command failed, and why, and passes
  // the failure on to whoever shows the state of the button.
  const command = useCallback(async (failureText: string, request: () => Promise<unknown>) => {
    const sid = sessionID // the conversation this command belongs to
    try {
      await request()
    } catch (err) {
      if (isCurrent(sid)) append({ role: 'system', content: `${failureText} ${describeError(err)}` })
      throw err
    }
  }, [sessionID, isCurrent, append])

  const stop = useCallback((taskID: string) =>
    command(t('assistant.taskStopFailed'), () => chatApi.stopTask(taskID)), [command])

  const stopActive = useCallback(async () => {
    if (!activeTask) return
    const sid = sessionID
    await stop(activeTask.id)
    if (!isCurrent(sid)) return
    append({ role: 'system', content: t('assistant.taskStopped') })
    setActiveTask(null)
  }, [activeTask, sessionID, isCurrent, append, stop])

  // Answers a task paused at the ask_operator node. An empty message is a plain
  // resume. The new state arrives over the event stream, like any other step.
  const resume = useCallback((taskID: string, message: string) =>
    command(t('assistant.taskResumeFailed'), () => chatApi.resumeTask(taskID, message)), [command])

  const decide = useCallback((taskID: string, proposalID: string, approved: boolean) =>
    command(t('assistant.approvalSendFailed'), () =>
      chatApi.decideTask(taskID, proposalID, approved, approved ? '' : t('assistant.operatorRejectedReason'))
    ), [command])

  const autoApprove = useCallback((taskID: string, enable: boolean) =>
    command(t('assistant.autoApproveToggleFailed'), () => chatApi.autoApproveTask(taskID, enable)), [command])

  return {
    activeTask, snapshots, activities,
    reset, hydrate, resync, track, dismiss, onTask, onActivity,
    stop, stopActive, resume, decide, autoApprove
  }
}
