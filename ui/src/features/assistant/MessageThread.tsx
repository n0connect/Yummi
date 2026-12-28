import {
  useCallback, useEffect, useLayoutEffect, useRef, useState,
  type KeyboardEvent, type UIEvent, type WheelEvent
} from 'react'
import { t } from '../../shared/i18n/strings'
import {
  EmptyWorkspace, ExecutionMessage, StreamingMessage, TaskCardMessage, TaskSummaryMessage, TextMessage,
  type LaunchModeID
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
  launchMode: LaunchModeID | null
  onLaunchMode: (mode: LaunchModeID | null) => void
  onCancelExecution: (executionID: string) => void
}

const SCROLL_UP_KEYS = new Set(['PageUp', 'ArrowUp', 'Home'])

/** The conversation. It follows new messages until the operator scrolls away. */
export function MessageThread({
  sessionID, thread, tasks, streamingText, isFresh, onUsePrompt, launchMode, onLaunchMode, onCancelExecution
}: MessageThreadProps): JSX.Element {
  const listRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const following = useRef(true)
  const lastScrollTop = useRef(0)
  const isAutoScrolling = useRef(false)
  const isSmoothScrolling = useRef(false)
  const autoScrollFrame = useRef<number | null>(null)
  const [unseen, setUnseen] = useState(false)
  const { messages, openExecutionID, liveOutputs } = thread
  const { activeTask, activities } = tasks

  const pinToBottom = useCallback(() => {
    const list = listRef.current
    if (!list) return
    isAutoScrolling.current = true
    isSmoothScrolling.current = false
    list.scrollTop = list.scrollHeight
    lastScrollTop.current = list.scrollTop
    if (autoScrollFrame.current !== null) cancelAnimationFrame(autoScrollFrame.current)
    autoScrollFrame.current = requestAnimationFrame(() => {
      isAutoScrolling.current = false
      autoScrollFrame.current = null
    })
  }, [])

  // Cancel any programmatic scroll the instant the operator takes control.
  const yieldToOperator = useCallback(() => {
    isAutoScrolling.current = false
    isSmoothScrolling.current = false
  }, [])

  useEffect(() => () => {
    if (autoScrollFrame.current !== null) cancelAnimationFrame(autoScrollFrame.current)
  }, [])

  // Reset follow state on session switch and immediately pin to bottom.
  useLayoutEffect(() => {
    following.current = true
    isSmoothScrolling.current = false
    setUnseen(false)
    pinToBottom()
  }, [sessionID, pinToBottom])

  // Keep pinned synchronously before paint whenever messages, execution cards,
  // live command output, task state, or streaming text update.
  useLayoutEffect(() => {
    if (following.current) pinToBottom()
  }, [messages, activeTask, streamingText, openExecutionID, liveOutputs, activities, pinToBottom])

  // Only surface "New activity" when actual new content arrives while scrolled up
  // (not when the operator manually expands an older execution card).
  const firstActivityMount = useRef(true)
  useEffect(() => {
    if (firstActivityMount.current) {
      firstActivityMount.current = false
      return
    }
    if (!following.current) setUnseen(true)
  }, [messages, activeTask, streamingText])

  // Pin to bottom across asynchronous layout changes: live output growth,
  // markdown rendering, OperatorDock appearing/disappearing, composer resize.
  useEffect(() => {
    const list = listRef.current
    const content = contentRef.current
    if (!list || !content || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      if (following.current) pinToBottom()
    })
    observer.observe(list)
    observer.observe(content)
    return () => observer.disconnect()
  }, [pinToBottom])

  const onScroll = ({ currentTarget: list }: UIEvent<HTMLDivElement>) => {
    const distance = list.scrollHeight - list.scrollTop - list.clientHeight
    const nearBottom = distance <= FOLLOW_DISTANCE
    if (nearBottom) {
      following.current = true
      isSmoothScrolling.current = false
      setUnseen(false)
      lastScrollTop.current = list.scrollTop
      return
    }
    if (isAutoScrolling.current || isSmoothScrolling.current) {
      lastScrollTop.current = list.scrollTop
      return
    }
    // Only unpin when the viewport actually moved upward (operator scrolled
    // away). If scrollTop stayed put or increased while still pinned, the
    // container shrank or content grew below — stay pinned instead of getting
    // stuck up above.
    if (list.scrollTop < lastScrollTop.current) {
      following.current = false
    } else if (following.current) {
      pinToBottom()
      return
    }
    lastScrollTop.current = list.scrollTop
  }

  const onWheel = (e: WheelEvent<HTMLDivElement>) => {
    if (e.deltaY < 0) yieldToOperator()
  }

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (SCROLL_UP_KEYS.has(e.key)) yieldToOperator()
  }

  const jumpToLatest = () => {
    const list = listRef.current
    following.current = true
    setUnseen(false)
    if (!list) return
    isSmoothScrolling.current = true
    if (typeof list.scrollTo === 'function') {
      list.scrollTo({ top: list.scrollHeight, behavior: 'smooth' })
    } else {
      pinToBottom()
    }
  }

  return (
    <div className="chat-thread-wrap">
      {/* role="log" with polite additions: new turns are noticed without
          interrupting. Only additions, so that a card's own updates (a progress
          bar) do not announce the whole region again. */}
      <div
        ref={listRef}
        className="chat-messages"
        role="log"
        aria-label={t('assistant.messagesLogAriaLabel')}
        aria-live="polite"
        aria-relevant="additions"
        onScroll={onScroll}
        onWheel={onWheel}
        onTouchMove={yieldToOperator}
        onPointerDown={yieldToOperator}
        onKeyDown={onKeyDown}
      >
        <div ref={contentRef} className="chat-messages-inner">
          {isFresh
            ? <EmptyWorkspace onUsePrompt={onUsePrompt} launchMode={launchMode} onLaunchMode={onLaunchMode} />
            : messages.map(msg => (
              <ThreadMessage key={msg.id} msg={msg} thread={thread} tasks={tasks} onCancelExecution={onCancelExecution} />
            ))}
          {streamingText !== null && <StreamingMessage text={streamingText} />}
        </div>
      </div>

      {unseen && (
        <button type="button" className="chat-follow-latest" onClick={jumpToLatest}>{t('assistant.followLatest')}</button>
      )}
    </div>
  )
}

type ThreadMessageProps = Pick<MessageThreadProps, 'thread' | 'tasks' | 'onCancelExecution'> & { msg: Message }

function ThreadMessage({ msg, thread, tasks, onCancelExecution }: ThreadMessageProps): JSX.Element | null {
  const { taskID, execution } = msg
  if (msg.role === 'task' && taskID) {
    const task = tasks.snapshots[taskID] || msg.task
    if (!task) return null
    return (
      <TaskCardMessage
        task={task}
        compact
        activities={tasks.activities[taskID]}
        onClose={() => tasks.dismiss(taskID)}
        subTasks={Object.values(tasks.snapshots).filter(child => child.parent_task_id === taskID)}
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
