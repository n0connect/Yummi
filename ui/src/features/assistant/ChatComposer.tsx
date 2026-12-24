import { useEffect, useRef, type KeyboardEvent, type RefObject } from 'react'
import { t, type StringKey } from '../../shared/i18n/strings'
import { AttachmentRow } from './AttachmentRow'
import { withAttachments, type Attachments } from './attachments'
import type { WebSearch } from './useAgentSettings'
import type { Proposals } from './useProposals'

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
  proposals: Proposals
  webSearch: WebSearch
  onSend: (message: string) => void
  onStopTask: () => void
}

/**
 * The input line. While commands are proposed and nothing is typed, its keys work
 * on the proposal list instead: arrows select, Enter runs, Escape clears.
 */
export function ChatComposer({
  input, onInput, inputRef, placeholder, isLoading, taskRunning,
  attachments, proposals, webSearch, onSend, onStopTask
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
  const choosing = proposals.items.length > 0 && !text

  const submit = () => {
    if (isLoading) return
    if (choosing && attachments.files.length === 0) {
      void proposals.approve(proposals.items[proposals.selected])
      return
    }
    if (!text && attachments.files.length === 0) return
    const message = withAttachments(text, attachments.files)
    attachments.clear()
    onInput('')
    onSend(message)
  }

  const proposalKeys: Record<string, () => void> = {
    ArrowUp: () => proposals.move(-1),
    ArrowDown: () => proposals.move(1),
    Enter: () => void proposals.approve(proposals.items[proposals.selected])
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return
    let action: (() => void) | undefined
    if (e.key === 'Escape' && proposals.items.length > 0) action = proposals.reset
    else if (choosing && e.key === 'c' && (e.metaKey || e.ctrlKey)) {
      action = () => proposals.copy(proposals.items[proposals.selected])
    } else if (choosing) action = proposalKeys[e.key]
    else if (e.key === 'Enter' && !e.shiftKey) action = submit
    if (!action) return
    e.preventDefault()
    action()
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
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48" />
          </svg>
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
          <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <circle cx="12" cy="12" r="10" />
            <line x1="2" y1="12" x2="22" y2="12" />
            <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
          </svg>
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
          // While proposals are showing, this input drives selection over
          // the listbox below via ArrowUp/ArrowDown/Enter (see
          // onKeyDown) — aria-controls + aria-activedescendant surface
          // that same relationship to assistive tech.
          aria-controls={proposals.items.length > 0 ? 'assistant-proposals-listbox' : undefined}
          aria-activedescendant={proposals.items.length > 0 ? `proposal-option-${proposals.selected}` : undefined}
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
            disabled={isLoading || (!input.trim() && attachments.files.length === 0 && proposals.items.length === 0)}
          >
            {proposals.items.length > 0 ? t('assistant.run') : t('assistant.send')}
          </button>
        )}
      </div>
    </div>
  )
}
