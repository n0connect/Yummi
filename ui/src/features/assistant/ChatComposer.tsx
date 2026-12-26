import { useEffect, useRef, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
import { Paperclip } from 'lucide-react'
import { t, type StringKey } from '../../shared/i18n/strings'
import { AttachmentRow } from './AttachmentRow'
import { withAttachments, type Attachments } from './attachments'
import { Button } from '../../shared/components/Button'

const MIN_HEIGHT = 48
const MAX_HEIGHT = 180

type ChatComposerProps = {
  input: string
  onInput: (text: string) => void
  inputRef: RefObject<HTMLTextAreaElement>
  placeholder: StringKey
  isLoading: boolean
  taskRunning: boolean
  taskPaused: boolean
  /** A decision waits for the operator; that is said instead of "running". */
  actionNeeded: boolean
  attachments: Attachments
  onSend: (message: string) => void
  onStopTask: () => void
  onStopReply: () => void
  /** The switches of this input line, shown inside it. */
  tools?: ReactNode
}

/** The chat input line. Operator decisions are handled exclusively in DecisionCard. */
export function ChatComposer({
  input, onInput, inputRef, placeholder, isLoading, taskRunning, taskPaused, actionNeeded,
  attachments, onSend, onStopTask, onStopReply, tools
}: ChatComposerProps): JSX.Element {
  const fileInputRef = useRef<HTMLInputElement>(null)

  // Grows with its text up to a limit, then scrolls.
  useEffect(() => {
    const el = inputRef.current
    if (!el) return
    el.style.height = 'auto'
    const wanted = el.scrollHeight
    el.style.height = `${Math.min(Math.max(wanted, MIN_HEIGHT), MAX_HEIGHT)}px`
    el.style.overflowY = wanted > MAX_HEIGHT ? 'auto' : 'hidden'
  }, [input, inputRef])

  const text = input.trim()

  const submit = () => {
    if (isLoading) return
    if (!text && attachments.files.length === 0) return
    const message = withAttachments(text, attachments.files)
    attachments.clear()
    onInput('')
    onSend(message)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      submit()
    }
  }

  return (
    <div className="chat-input-area">
      {attachments.files.length > 0 && <AttachmentRow files={attachments.files} onRemove={attachments.remove} />}

      <div className="composer">
        <textarea
          ref={inputRef}
          value={input}
          onChange={(e) => onInput(e.target.value)}
          onKeyDown={onKeyDown}
          rows={1}
          placeholder={t(placeholder)}
          aria-label={t('assistant.chatInputAriaLabel')}
          disabled={isLoading}
        />
        <div className="composer-row">
          <button
            type="button"
            className="btn-attach"
            onClick={() => fileInputRef.current?.click()}
            title={t('assistant.attachFiles')}
            aria-label={t('assistant.attachFiles')}
            disabled={isLoading}
          >
            <Paperclip size={18} strokeWidth={2} aria-hidden="true" />
          </button>
          <input
            ref={fileInputRef}
            type="file"
            multiple
            style={{ display: 'none' }}
            onChange={(e) => {
              if (e.target.files && e.target.files.length > 0) {
                void attachments.add(Array.from(e.target.files))
              }
              e.target.value = ''
            }}
          />
          {tools}
          <span className="composer-spacer" />
          {taskRunning || isLoading ? (
            <>
              {/* The one place that says work is going on, next to the way to stop it. */}
              {!actionNeeded && (
                <span className="running-indicator" role="status" aria-live="polite">
                  {taskPaused
                    ? <span aria-hidden="true">⏸</span>
                    : <span className="loading-dot pulse" aria-hidden="true">●</span>}
                  {t(taskPaused ? 'taskTracker.status.paused'
                    : taskRunning ? 'assistant.taskRunningIndicator' : 'assistant.replyPreparingIndicator')}
                </span>
              )}
              <Button
                kind="danger"
                onClick={taskRunning ? onStopTask : onStopReply}
                title={t(taskRunning ? 'assistant.stopTaskTitle' : 'assistant.stopResponseButton')}
              >
                {t(taskRunning ? 'taskTracker.stop' : 'assistant.stopResponseButton')}
              </Button>
            </>
          ) : (
            <Button
              kind="primary"
              onClick={() => submit()}
              disabled={!text && attachments.files.length === 0}
            >
              {t('assistant.send')}
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}
