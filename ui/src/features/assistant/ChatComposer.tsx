import { useEffect, useRef, type KeyboardEvent, type RefObject } from 'react'
import { Globe, Paperclip } from 'lucide-react'
import { t, type StringKey } from '../../shared/i18n/strings'
import { AttachmentRow } from './AttachmentRow'
import { withAttachments, type Attachments } from './attachments'
import type { WebSearch } from './useAgentSettings'

const MIN_HEIGHT = 48
const MAX_HEIGHT = 180

type ChatComposerProps = {
  input: string
  onInput: (text: string) => void
  inputRef: RefObject<HTMLTextAreaElement>
  placeholder: StringKey
  isLoading: boolean
  taskRunning: boolean
  attachments: Attachments
  webSearch: WebSearch
  onSend: (message: string) => void
  onStopTask: () => void
}

/** The chat input line. Operator decisions are handled exclusively in DecisionCard. */
export function ChatComposer({
  input, onInput, inputRef, placeholder, isLoading, taskRunning,
  attachments, webSearch, onSend, onStopTask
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

      <div className="chat-input-row">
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
        <button
          type="button"
          className={`btn-web-search ${webSearch.enabled ? 'active' : ''}`}
          disabled={webSearch.updating || isLoading}
          aria-busy={webSearch.updating}
          onClick={() => void webSearch.toggle()}
          title={webSearch.enabled ? t('assistant.webSearchActive') : t('assistant.webSearchInactive')}
          aria-label={webSearch.enabled ? t('assistant.webSearchActive') : t('assistant.webSearchInactive')}
          aria-pressed={webSearch.enabled}
        >
          <Globe size={17} strokeWidth={2} aria-hidden="true" />
          {webSearch.enabled && <span className="btn-web-search-badge">{t('assistant.webSearchBadge')}</span>}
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
        {taskRunning ? (
          <button
            type="button"
            className="btn-stop"
            onClick={() => onStopTask()}
            title={t('assistant.stopTaskTitle')}
          >
            {t('taskTracker.stop')}
          </button>
        ) : (
          <button
            type="button"
            className="btn-send"
            onClick={() => submit()}
            disabled={isLoading || (!text && attachments.files.length === 0)}
          >
            {t('assistant.send')}
          </button>
        )}
      </div>
    </div>
  )
}
