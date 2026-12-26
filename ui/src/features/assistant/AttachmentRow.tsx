import { FileText, X } from 'lucide-react'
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
            <FileText size={13} strokeWidth={2} aria-hidden="true" />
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
            <X size={11} strokeWidth={2.5} aria-hidden="true" />
          </button>
        </div>
      ))}
    </div>
  )
}
