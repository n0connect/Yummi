import type { ExecutionRecord } from '../../entities/types'
import { t } from '../../shared/i18n/strings'

type HoldCardProps = {
  record: ExecutionRecord
  busy: boolean
  onDecide: (approved: boolean) => void
}

/** A command whose target the gateway does not allow yet (Ask mode). */
export function EgressCard({ record, busy, onDecide }: HoldCardProps): JSX.Element {
  return (
    <div className="egress-card">
      <div className="egress-main">
        <span className="egress-title">{t('assistant.egressApprovalTitle')}</span>
        <code className="egress-target">
          {record.egress_target || record.command}
        </code>
        <span className="egress-hint">
          {t('assistant.egressHint')}
        </span>
      </div>
      <div className="egress-actions">
        <button
          className="btn-approve"
          disabled={busy}
          onClick={() => onDecide(true)}
        >
          {t('assistant.allow')}
        </button>
        <button
          className="btn-reject"
          disabled={busy}
          onClick={() => onDecide(false)}
          title={t('common.reject')}
        >
          {t('assistant.deny')}
        </button>
      </div>
    </div>
  )
}

/** Output that matched the content scanner and has not been shown to the model. */
export function ThreatCard({ record, busy, onDecide }: HoldCardProps): JSX.Element {
  return (
    <div className="threat-card">
      <div className="threat-main">
        <span className="threat-title">
          {t('assistant.threatCardTitle')}
        </span>
        <code className="threat-command">{record.command}</code>
        <span className="threat-hint">
          {record.security_banner ||
            t('assistant.threatDefaultHint')}
        </span>
        <span className="threat-operator-note">
          {t('assistant.threatOperatorNote')}
        </span>
        {(record.output || record.error) && (
          <pre className="threat-output">
            {record.output || record.error}
          </pre>
        )}
      </div>
      <div className="threat-actions">
        <button
          className="btn-approve"
          disabled={busy}
          onClick={() => onDecide(true)}
        >
          {t('assistant.forwardToAgent')}
        </button>
        <button
          className="btn-threat-reject"
          disabled={busy}
          onClick={() => onDecide(false)}
          title={t('assistant.keepFromAgent')}
        >
          {t('assistant.keepFromAgent')}
        </button>
      </div>
    </div>
  )
}
