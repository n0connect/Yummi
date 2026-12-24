import { t } from '../../shared/i18n/strings'
import { formatBytes, type AttachedFile } from './attachments'

type AttachmentRowProps = { files: AttachedFile[]; onRemove: (id: string) => void }

/** The files that go out with the next message. */
export function AttachmentRow({ files, onRemove }: AttachmentRowProps): JSX.Element {
  return (
    <div className="chat-attachments-row" aria-label={t('assistant.attachFiles')}>
      {files.map((file) => (
        <div key={file.id} className="attachment-chip">
          <span className="attachment-icon" aria-hidden="true">
            <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
              <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
              <polyline points="14 2 14 8 20 8" />
            </svg>
          </span>
          <span className="attachment-name" title={file.name}>{file.name}</span>
          <span className="attachment-size">{formatBytes(file.size)}</span>
          <button
            type="button"
            className="attachment-remove-btn"
            onClick={() => onRemove(file.id)}
            title={t('assistant.removeAttachment')}
            aria-label={`${t('assistant.removeAttachment')} ${file.name}`}
          >
            <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <line x1="18" y1="6" x2="6" y2="18" />
              <line x1="6" y1="6" x2="18" y2="18" />
            </svg>
          </button>
        </div>
      ))}
    </div>
  )
}
