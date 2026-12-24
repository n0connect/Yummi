import { t } from '../../shared/i18n/strings'

type AssistantHeaderProps = {
  /** Decisions the operator has to make. */
  actionCount: number
  taskRunning: boolean
  taskPaused: boolean
  isLoading: boolean
  onStopReply: () => void
  onNewChat: () => void
}

export function AssistantHeader({
  actionCount, taskRunning, taskPaused, isLoading, onStopReply, onNewChat
}: AssistantHeaderProps): JSX.Element {
  return (
    <div className="panel-header">
      <span className="panel-header-title">{t('statusBar.nav.agent')}</span>
      {actionCount > 0 && (
        <span className="running-indicator operator-required" role="status">
          {t('assistant.operatorActions')} ({actionCount})
        </span>
      )}
      {taskRunning && !taskPaused && actionCount === 0 && (
        <span className="running-indicator" role="status" aria-live="polite">
          <span className="loading-dot pulse" aria-hidden="true">●</span> {t('assistant.taskRunningIndicator')}
        </span>
      )}
      {taskPaused && (
        <span className="running-indicator" role="status" aria-live="polite">
          <span aria-hidden="true">⏸</span> {t('taskTracker.status.paused')}
        </span>
      )}
      {!taskRunning && isLoading && (
        <span className="running-indicator" role="status" aria-live="polite">
          <span className="loading-dot pulse" aria-hidden="true">●</span> {t('assistant.replyPreparingIndicator')}
          <button
            type="button"
            className="small-button chat-stop-btn"
            onClick={onStopReply}
            title={t('assistant.stopResponseButton')}
          >
            {t('assistant.stopResponseButton')}
          </button>
        </span>
      )}
      <span className="panel-header-actions">
        <button className="small-button" onClick={onNewChat}>
          {t('assistant.newChatButton')}
        </button>
      </span>
    </div>
  )
}
