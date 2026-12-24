import { useEffect, useRef, useState, type UIEvent } from 'react'
import { t } from '../../shared/i18n/strings'
import { logger } from '../../shared/logging/logger'
import {
  EmptyWorkspace, ExecutionMessage, StreamingMessage, TaskCardMessage, TaskSummaryMessage, TextMessage
} from './MessageRenderers'
import type { Message } from './messageTypes'
import type { useTasks } from './useTasks'
import type { useThread } from './useThread'

// Closer to the end than this counts as "reading along".
const FOLLOW_DISTANCE = 64

type MessageThreadProps = {
  sessionID: string
  thread: ReturnType<typeof useThread>
  tasks: ReturnType<typeof useTasks>
  streamingText: string | null
  isFresh: boolean
  onUsePrompt: (prompt: string) => void
  onLaunchTarget: (goal: string) => void
  onCancelExecution: (executionID: string) => void
}

/** The conversation. It follows new messages until the operator scrolls away. */
export function MessageThread({
  sessionID, thread, tasks, streamingText, isFresh, onUsePrompt, onLaunchTarget, onCancelExecution
}: MessageThreadProps): JSX.Element {
  const endRef = useRef<HTMLDivElement>(null)
  const following = useRef(true)
  const [unseen, setUnseen] = useState(false)
  const { messages } = thread
  const { activeTask } = tasks

  useEffect(() => {
    if (following.current) endRef.current?.scrollIntoView({ behavior: 'auto', block: 'end' })
    else setUnseen(true)
  }, [messages, activeTask, streamingText])

  useEffect(() => {
    following.current = true
    setUnseen(false)
  }, [sessionID])

  const onScroll = ({ currentTarget: list }: UIEvent<HTMLDivElement>) => {
    following.current = list.scrollHeight - list.scrollTop - list.clientHeight < FOLLOW_DISTANCE
    if (following.current) setUnseen(false)
  }

  const jumpToLatest = () => {
    following.current = true
    setUnseen(false)
    endRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' })
  }

  return (
    <>
      {/* role="log" with polite additions: new turns are noticed without
          interrupting. Only additions, so that a card's own updates (a progress
          bar) do not announce the whole region again. */}
      <div
        className="chat-messages"
        role="log"
        aria-label={t('assistant.messagesLogAriaLabel')}
        aria-live="polite"
        aria-relevant="additions"
        onScroll={onScroll}
      >
        {isFresh
          ? <EmptyWorkspace onUsePrompt={onUsePrompt} onLaunchTarget={onLaunchTarget} />
          : messages.map(msg => (
            <ThreadMessage key={msg.id} msg={msg} thread={thread} tasks={tasks} onCancelExecution={onCancelExecution} />
          ))}
        {streamingText !== null && <StreamingMessage text={streamingText} />}
        <div ref={endRef} />
      </div>

      {unseen && (
        <button type="button" className="chat-follow-latest" onClick={jumpToLatest}>{t('assistant.followLatest')}</button>
      )}
    </>
  )
}

type ThreadMessageProps = Pick<MessageThreadProps, 'thread' | 'tasks' | 'onCancelExecution'> & { msg: Message }

function ThreadMessage({ msg, thread, tasks, onCancelExecution }: ThreadMessageProps): JSX.Element | null {
  const { taskID, execution } = msg
  if (msg.role === 'task' && taskID) {
    const task = tasks.snapshots[taskID] || msg.task
    if (!task) return null
    // The task hook has already told the operator in the thread; the card itself
    // has no place for an error.
    const settled = (request: Promise<void>) => request.catch(logger.tolerate('task card command'))
    return (
      <TaskCardMessage
        task={task}
        showOperatorControls={false}
        compact
        activities={tasks.activities[taskID]}
        onClose={() => tasks.dismiss(taskID)}
        onApprove={(pid, approved) => tasks.decide(taskID, pid, approved)}
        onStop={() => settled(tasks.stopActive())}
        onResume={message => settled(tasks.resume(taskID, message))}
        subTasks={Object.values(tasks.snapshots).filter(child => child.parent_task_id === taskID)}
        onApproveSub={(subTaskID, pid, approved) => tasks.decide(subTaskID, pid, approved)}
        onToggleAutoApprove={enable => tasks.autoApprove(taskID, enable)}
      />
    )
  }
  if (msg.role === 'task_summary') {
    return (
      <TaskSummaryMessage
        task={(taskID ? tasks.snapshots[taskID] : undefined) || msg.task}
        content={msg.content}
        timestamp={msg.timestamp}
      />
    )
  }
  if (msg.role === 'execution' && execution) {
    return (
      <ExecutionMessage
        content={msg.content}
        execution={execution}
        liveOutput={thread.liveOutputs[execution.id]}
        onCancel={onCancelExecution}
        isOpen={thread.openExecutionID === execution.id}
        onToggle={open => thread.setOpenExecutionID(open ? execution.id : null)}
      />
    )
  }
  return <TextMessage role={msg.role} content={msg.content} timestamp={msg.timestamp} />
}
