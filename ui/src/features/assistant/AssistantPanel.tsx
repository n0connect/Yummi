import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ActivityEvent } from '../../entities/types'
import { Toast, useToast } from '../../shared/components/Toast'
import { DropOverlay } from '../../shared/components/DropOverlay'
import { t, type StringKey } from '../../shared/i18n/strings'
import { useFileDrop } from '../../shared/lib/useFileDrop'
import { logger } from '../../shared/logging/logger'
import { useChatStream } from '../chat/useChatStream'
import { useDecisions } from '../decisions/useDecisions'
import { useAttachments } from './attachments'
import { ChatComposer } from './ChatComposer'
import { ApprovalModeSelect } from './ApprovalModeSelect'
import { ContextBar } from './ContextBar'
import { HistoryBanners } from './HistoryBanners'
import type { SessionHistory } from './hydrateThread'
import { freshWelcome, loadDefaultMessages, saveDefaultMessages, TERMINAL, WELCOME } from './messageStorage'
import { launchGoal, type LaunchModeID } from './MessageRenderers'
import { MessageThread } from './MessageThread'
import type { Message } from './messageTypes'
import { OperatorDock } from './OperatorDock'
import { TurnStatusLine } from './TurnStatusLine'
import { useApprovalMode, useContextWindow, useWebSearch } from './useAgentSettings'
import { useSystemStatus } from '../system/useSystemStatus'
import { useChatTurn } from './useChatTurn'
import { useConversation } from './useConversation'
import { useCurrentSession } from './useCurrentSession'
import { useExecutionEvents } from './useExecutionEvents'
import { useSessionHistory } from './useSessionHistory'
import { useTasks } from './useTasks'
import { useThread } from './useThread'
import { WebSearchToggle } from './WebSearchToggle'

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

const isWelcomeOnly = (messages: Message[]): boolean =>
  messages.length === 1 && messages[0].role === 'system' && messages[0].content === WELCOME.content

export function AssistantPanel({
  sessionID, onSessionChange, onSessionsChanged, newChatRequest = 0
}: AssistantPanelProps): JSX.Element {
  const [input, setInput] = useState('')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const focusInput = useCallback(() => inputRef.current?.focus(), [])
  const isCurrent = useCurrentSession(sessionID)

  const { note, notify } = useToast()
  const thread = useThread()
  const { append } = thread
  const tasks = useTasks({ sessionID, isCurrent, append, showSummary: thread.upsertSummary, notify })
  const decisions = useDecisions({ sessionID, isCurrent, append, onResolved: focusInput, notify })
  const turn = useChatTurn({ sessionID, isCurrent, append })
  const { isLoading } = turn
  const approval = useApprovalMode(append)
  const contextWindow = useContextWindow()
  const systemStatus = useSystemStatus()
  const conductor = systemStatus?.modules?.find(m => m.name === 'conductor')
  const activeModel = conductor
    ? {
        backend: typeof conductor.meta?.backend === 'string' ? conductor.meta.backend : undefined,
        model: typeof conductor.meta?.model === 'string' ? conductor.meta.model : undefined,
        status: conductor.status,
      }
    : null
  const webSearch = useWebSearch(append)
  const attachments = useAttachments(focusInput)
  const conversation = useConversation({
    sessionID, isCurrent, append, runTurn: turn.run,
    onDecisionsChanged: decisions.refresh, trackTask: tasks.track,
    onSessionChange, onSessionsChanged
  })
  const executions = useExecutionEvents({
    sessionID, thread, onDecisionNeeded: decisions.refresh, analyze: conversation.analyze
  })
  const drop = useFileDrop(files => void attachments.add(files))
  // Picked on the welcome screen: the next message is then a target.
  const [launchMode, setLaunchMode] = useState<LaunchModeID | null>(null)
  const resetLaunchMode = useCallback(() => setLaunchMode(null), [])

  // ── Session switch ─────────────────────────────────────────────────────────
  // Every hook that holds something of a session is listed here, once.

  const resetThread = thread.reset
  const resetters = [tasks.reset, turn.reset, conversation.reset, attachments.clear, decisions.clearError, resetLaunchMode]
  const resetSession = useCallback((initial?: Message[]) => {
    resetThread(initial)
    for (const reset of resetters) reset()
    // eslint-disable-next-line react-hooks/exhaustive-deps -- the list is rebuilt per render, its members are stable
  }, [resetThread, ...resetters])

  const leaveSession = useCallback((next: string) =>
    resetSession(next === 'default' ? loadDefaultMessages() : undefined), [resetSession])
  const { hydrate: hydrateThread } = thread
  const { hydrate: hydrateTasks, resync: resyncTasks } = tasks
  const showHistory = useCallback((history: SessionHistory) => {
    hydrateThread(history)
    hydrateTasks(history.tasks, history.activities)
  }, [hydrateThread, hydrateTasks])
  const history = useSessionHistory({ sessionID, onReset: leaveSession, onLoaded: showHistory })

  useEffect(() => {
    if (sessionID === 'default') saveDefaultMessages(thread.messages)
  }, [thread.messages, sessionID])

  const { refresh: refreshDecisions } = decisions
  const resync = useCallback(() => {
    resyncTasks(sessionID)
    refreshDecisions()
  }, [sessionID, resyncTasks, refreshDecisions])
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
    onSessionsChanged,
    onDecisionChanged: refreshDecisions,
  })

  // ── Input ──────────────────────────────────────────────────────────────────

  useEffect(focusInput, [focusInput])

  const send = async (message: string, fresh: boolean) => {
    const text = message.trim()
    if (!text || isLoading) return
    const sid = sessionID
    setInput('')
    await conversation.send(text, fresh)
    if (isCurrent(sid)) focusInput()
  }

  const pickLaunchMode = (mode: LaunchModeID | null) => {
    setLaunchMode(mode)
    focusInput()
  }

  const usePrompt = (prompt: string) => {
    setLaunchMode(null)
    setInput(prompt)
    requestAnimationFrame(focusInput)
  }

  // ── Derived state ──────────────────────────────────────────────────────────

  const { activeTask } = tasks
  const taskRunning = activeTask !== null && !TERMINAL.has(activeTask.status)
  // A paused task counts as running for the input line and the stop button, but
  // its loop has stopped: a pulsing "running" would contradict its resume card.
  const taskPaused = activeTask?.status === 'paused'
  const actionCount = decisions.count
  const charCount = useMemo(
    () => thread.messages.reduce((sum, msg) => sum + msg.content.length, 0), [thread.messages])
  const isFresh = !history.loading && !history.failed && !activeTask &&
    decisions.count === 0 && isWelcomeOnly(thread.messages)

  const armedMode = isFresh ? launchMode : null

  const submit = (message: string) => {
    setLaunchMode(null)
    void send(armedMode ? launchGoal(armedMode, message) : message, isFresh)
  }

  const placeholder: StringKey =
    armedMode ? 'assistant.targetLauncher.placeholder'
    : decisions.current?.kind === 'step_budget' ? 'assistant.inputPlaceholderStepBudget'
      : taskPaused ? 'assistant.inputPlaceholderTaskPaused'
        : taskRunning ? 'assistant.inputPlaceholderTaskRunning'
          : isLoading ? 'assistant.inputPlaceholderProcessing'
            : decisions.count > 0 ? 'assistant.inputPlaceholderProposalReady'
              : 'assistant.inputPlaceholderDefault'

  return (
    <section
      className={`panel panel-left ${drop.isDraggingOver ? 'dragging-file' : ''}`}
      aria-label={t('statusBar.nav.agent')}
      {...drop.handlers}
    >
      <Toast note={note} />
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
          launchMode={launchMode}
          onLaunchMode={pickLaunchMode}
          onCancelExecution={id => void executions.cancel(id)}
        />
        <OperatorDock decisions={decisions} />
        <ChatComposer
          input={input}
          onInput={setInput}
          inputRef={inputRef}
          placeholder={placeholder}
          isLoading={isLoading}
          taskRunning={taskRunning}
          taskPaused={taskPaused}
          actionNeeded={actionCount > 0}
          attachments={attachments}
          onSend={submit}
          onStopTask={() => { tasks.stopActive().catch(logger.tolerate('stop task')) }}
          onStopReply={turn.stop}
          tools={
            <>
              <ApprovalModeSelect mode={approval.mode} onChange={mode => void approval.change(mode)} />
              <WebSearchToggle webSearch={webSearch} disabled={isLoading} />
            </>
          }
        />
        <ContextBar
          charCount={charCount}
          countedTokens={turn.contextTokens}
          contextWindow={contextWindow}
          activeModel={activeModel}
        >
          {turn.status && !isLoading && <TurnStatusLine status={turn.status} />}
          {actionCount > 0 && (
            <span className="running-indicator operator-required" role="status">
              {t('assistant.operatorActions')} ({actionCount})
            </span>
          )}
        </ContextBar>
      </div>
    </section>
  )
}
