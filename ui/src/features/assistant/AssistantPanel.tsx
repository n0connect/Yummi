import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ActivityEvent, AgentTask } from '../../entities/types'
import { DropOverlay } from '../../shared/components/DropOverlay'
import { t, type StringKey } from '../../shared/i18n/strings'
import { useFileDrop } from '../../shared/lib/useFileDrop'
import { logger } from '../../shared/logging/logger'
import { useChatStream } from '../chat/useChatStream'
import { AssistantHeader } from './AssistantHeader'
import { useAttachments } from './attachments'
import { ChatComposer } from './ChatComposer'
import { ContextBar } from './ContextBar'
import { HistoryBanners } from './HistoryBanners'
import type { SessionHistory } from './hydrateThread'
import { freshWelcome, loadDefaultMessages, saveDefaultMessages, TERMINAL, WELCOME } from './messageStorage'
import { MessageThread } from './MessageThread'
import type { Message } from './messageTypes'
import { MiniSandboxPreview } from './MiniSandboxPreview'
import { OperatorDock } from './OperatorDock'
import { TurnStatusLine } from './TurnStatusLine'
import { useApprovalMode, useContextWindow, useWebSearch } from './useAgentSettings'
import { useChatTurn } from './useChatTurn'
import { useConversation } from './useConversation'
import { useCurrentSession } from './useCurrentSession'
import { useExecutionEvents } from './useExecutionEvents'
import { useExecutionHolds } from './useExecutionHolds'
import { useOperatorActions } from './useOperatorActions'
import { useProposals } from './useProposals'
import { useSessionHistory } from './useSessionHistory'
import { useTasks } from './useTasks'
import { useThread } from './useThread'

type AssistantPanelProps = {
  // Owned by ChatPage so the session rail can switch it. "default" is the ad-hoc
  // bucket (sessionStorage); any other value is a stored session.
  sessionID: string
  onSessionChange: (sessionID: string) => void
  // Tells the rail to refresh its list (new or renamed session).
  onSessionsChanged: () => void
  // Incremented by the rail's compact "new" action.
  newChatRequest?: number
}

const waitsForOperator = (task: AgentTask): boolean =>
  task.status === 'paused' || (task.status === 'awaiting_approval' && Boolean(task.pending_proposal_id))

// The untranslated prefix the backend gives a budget pause (eino/budget.go,
// budgetPausePrefix); TaskTracker checks the same one.
const isBudgetPause = (task: AgentTask | null): boolean =>
  task?.status === 'paused' && (task.question ?? '').startsWith('Step budget exhausted')

const isWelcomeOnly = (messages: Message[]): boolean =>
  messages.length === 1 && messages[0].role === 'system' && messages[0].content === WELCOME.content

export function AssistantPanel({
  sessionID, onSessionChange, onSessionsChanged, newChatRequest = 0
}: AssistantPanelProps): JSX.Element {
  const [input, setInput] = useState('')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const focusInput = useCallback(() => inputRef.current?.focus(), [])
  const isCurrent = useCurrentSession(sessionID)

  const thread = useThread()
  const { append } = thread
  const tasks = useTasks({ sessionID, isCurrent, append, showSummary: thread.upsertSummary })
  const holds = useExecutionHolds({ sessionID, isCurrent, append })
  const turn = useChatTurn({ sessionID, isCurrent, append })
  const { isLoading } = turn
  const approval = useApprovalMode(append)
  const contextWindow = useContextWindow()
  const webSearch = useWebSearch(append)
  const attachments = useAttachments(focusInput)
  const proposals = useProposals({
    sessionID, isCurrent, append, approvalMode: approval.mode, isLoading, setIsLoading: turn.setIsLoading, focusInput
  })
  const conversation = useConversation({
    sessionID, isCurrent, append, runTurn: turn.run, showProposals: proposals.show, trackTask: tasks.track,
    onSessionChange, onSessionsChanged
  })
  const executions = useExecutionEvents({ sessionID, thread, holds, analyze: conversation.analyze })
  const actions = useOperatorActions(sessionID, isCurrent)
  const drop = useFileDrop(files => void attachments.add(files))

  // ── Session switch ─────────────────────────────────────────────────────────
  // Every hook that holds something of a session is listed here, once.

  const resetThread = thread.reset
  const resetters = [tasks.reset, holds.reset, turn.reset, proposals.reset, conversation.reset, attachments.clear]
  const resetSession = useCallback((initial?: Message[]) => {
    resetThread(initial)
    for (const reset of resetters) reset()
    // eslint-disable-next-line react-hooks/exhaustive-deps -- the list is rebuilt per render, its members are stable
  }, [resetThread, ...resetters])

  const leaveSession = useCallback((next: string) =>
    resetSession(next === 'default' ? loadDefaultMessages() : undefined), [resetSession])
  const { hydrate: hydrateThread } = thread
  const { hydrate: hydrateTasks, resync: resyncTasks } = tasks
  const { hydrate: hydrateHolds, resync: resyncHolds } = holds
  const showHistory = useCallback((history: SessionHistory) => {
    hydrateThread(history)
    hydrateHolds(history.executions)
    hydrateTasks(history.tasks, history.activities)
  }, [hydrateThread, hydrateHolds, hydrateTasks])
  const history = useSessionHistory({ sessionID, onReset: leaveSession, onLoaded: showHistory })

  useEffect(() => {
    if (sessionID === 'default') saveDefaultMessages(thread.messages)
  }, [thread.messages, sessionID])

  // Also for "default", which has no stored messages but may well have a running
  // task or a held command, and again whenever events may have been missed.
  const resync = useCallback(() => {
    resyncTasks(sessionID)
    resyncHolds(sessionID)
  }, [sessionID, resyncTasks, resyncHolds])
  useEffect(resync, [resync])

  const { startSession } = conversation
  const newChat = useCallback(() => {
    resetSession([freshWelcome()])
    void startSession()
  }, [resetSession, startSession])

  const handledNewChat = useRef(newChatRequest)
  useEffect(() => {
    if (newChatRequest === handledNewChat.current) return
    handledNewChat.current = newChatRequest
    newChat()
  }, [newChatRequest, newChat])

  // ── Events ─────────────────────────────────────────────────────────────────

  const { narrate } = thread
  const { onActivity: recordActivity } = tasks
  const onActivity = useCallback((event: ActivityEvent) => {
    if (event.session_id !== sessionID) return
    recordActivity(event)
    narrate(event)
  }, [sessionID, recordActivity, narrate])

  useChatStream({
    sessionID,
    onExecution: executions.onExecution,
    onTask: tasks.onTask,
    onActivity,
    onChatStream: turn.onStream,
    onReconnect: resync,
    onSessionsChanged
  })

  // ── Input ──────────────────────────────────────────────────────────────────

  useEffect(focusInput, [focusInput])

  const send = async (message: string) => {
    const text = message.trim()
    if (!text || isLoading) return
    const sid = sessionID
    setInput('')
    await conversation.send(text)
    if (isCurrent(sid)) focusInput()
  }

  const usePrompt = (prompt: string) => {
    setInput(prompt)
    requestAnimationFrame(focusInput)
  }

  // ── Derived state ──────────────────────────────────────────────────────────

  const { activeTask } = tasks
  const taskRunning = activeTask !== null && !TERMINAL.has(activeTask.status)
  // A paused task counts as running for the input line and the stop button, but
  // its loop has stopped: a pulsing "running" would contradict its resume card.
  const taskPaused = activeTask?.status === 'paused'
  const pendingTasks = useMemo(() => {
    const known = activeTask ? { ...tasks.snapshots, [activeTask.id]: activeTask } : tasks.snapshots
    return Object.values(known).filter(task => task.session_id === sessionID && waitsForOperator(task))
  }, [tasks.snapshots, activeTask, sessionID])
  const actionCount = pendingTasks.length + holds.egress.length + holds.threat.length + proposals.items.length
  const charCount = useMemo(
    () => thread.messages.reduce((sum, msg) => sum + msg.content.length, 0), [thread.messages])
  const isFresh = !history.loading && !history.failed && !activeTask &&
    proposals.items.length === 0 && isWelcomeOnly(thread.messages)

  const placeholder: StringKey =
    isBudgetPause(activeTask) ? 'assistant.inputPlaceholderStepBudget'
      : taskPaused ? 'assistant.inputPlaceholderTaskPaused'
        : taskRunning ? 'assistant.inputPlaceholderTaskRunning'
          : isLoading ? 'assistant.inputPlaceholderProcessing'
            : proposals.items.length > 0 ? 'assistant.inputPlaceholderProposalReady'
              : 'assistant.inputPlaceholderDefault'

  return (
    <section className={`panel panel-left ${drop.isDraggingOver ? 'dragging-file' : ''}`} {...drop.handlers}>
      <MiniSandboxPreview />
      <AssistantHeader
        actionCount={actionCount}
        taskRunning={taskRunning}
        taskPaused={taskPaused}
        isLoading={isLoading}
        onStopReply={turn.stop}
        onNewChat={newChat}
      />

      <div className="chat-area">
        {drop.isDraggingOver && (
          <DropOverlay
            title={t('assistant.dropzoneTitle')}
            hint={t('assistant.dropzoneHint')}
            onDragLeave={drop.handlers.onDragLeave}
            onDrop={drop.handlers.onDrop}
          />
        )}
        <HistoryBanners loading={history.loading} failed={history.failed} onRetry={history.reload} />
        <MessageThread
          sessionID={sessionID}
          thread={thread}
          tasks={tasks}
          streamingText={turn.streamingText}
          isFresh={isFresh}
          onUsePrompt={usePrompt}
          onLaunchTarget={goal => void send(goal)}
          onCancelExecution={id => void executions.cancel(id)}
        />
        <OperatorDock
          actionCount={actionCount}
          pendingTasks={pendingTasks}
          tasks={tasks}
          holds={holds}
          proposals={proposals}
          actions={actions}
          isLoading={isLoading}
        />
        <ChatComposer
          input={input}
          onInput={setInput}
          inputRef={inputRef}
          placeholder={placeholder}
          isLoading={isLoading}
          taskRunning={taskRunning}
          attachments={attachments}
          proposals={proposals}
          webSearch={webSearch}
          onSend={message => void send(message)}
          onStopTask={() => { tasks.stopActive().catch(logger.tolerate('stop task')) }}
        />
        {turn.status && !isLoading && <TurnStatusLine status={turn.status} />}
        <ContextBar
          charCount={charCount}
          contextWindow={contextWindow}
          messageCount={thread.messages.length}
          approvalMode={approval.mode}
          onApprovalModeChange={mode => void approval.change(mode)}
        />
      </div>
    </section>
  )
}
