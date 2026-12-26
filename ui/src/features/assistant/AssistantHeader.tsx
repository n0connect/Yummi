import { t } from '../../shared/i18n/strings'
import { Button } from '../../shared/components/Button'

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
          <Button
            onClick={onStopReply}
            title={t('assistant.stopResponseButton')}
          >
            {t('assistant.stopResponseButton')}
          </Button>
        </span>
      )}
      <span className="panel-header-actions">
        <Button onClick={onNewChat}>
          {t('assistant.newChatButton')}
        </Button>
      </span>
    </div>
  )
}
