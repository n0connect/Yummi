import { t } from '../../shared/i18n/strings'
import { sanitizeOperatorText } from '../../shared/lib/operatorText'
import type { Proposals } from './useProposals'

const RISK_COLOURS: Record<string, string> = {
  low: 'var(--green)',
  medium: 'var(--yellow)',
  high: 'var(--orange)',
  critical: 'var(--red)'
}

type ProposalListProps = { proposals: Proposals; isLoading: boolean }

/** The commands the conductor suggests. The input line drives the selection. */
export function ProposalList({ proposals, isLoading }: ProposalListProps): JSX.Element {
  return (
    <div className="proposals-bar">
      <div className="proposals-header">
        <span className="proposals-title">
          {proposals.items.length}{t('assistant.proposalsReadyAfter')}
        </span>
        <span className="proposals-hint">
          {t('assistant.proposalsHint')}
        </span>
      </div>
      <div
        className="proposals-list"
        id="assistant-proposals-listbox"
        role="listbox"
        aria-label={t('assistant.proposalsListAriaLabel')}
      >
        {proposals.items.map((p, idx) => (
          <div
            key={p.id ?? idx}
            id={`proposal-option-${idx}`}
            role="option"
            aria-selected={idx === proposals.selected}
            className={`proposal-card ${idx === proposals.selected ? 'selected' : ''}`}
            onClick={() => proposals.select(idx)}
          >
            <div className="proposal-main">
              <code className="proposal-command">$ {p.command}</code>
              {p.force_approval_reason && (
                <div className="proposal-forced-reason" role="note">
                  {sanitizeOperatorText(p.force_approval_reason)}
                </div>
              )}
              {p.rationale && (
                <div className="proposal-rationale">
                  {sanitizeOperatorText(p.rationale)}
                </div>
              )}
            </div>
            <div className="proposal-actions">
              <span
                className="proposal-risk"
                style={{ color: RISK_COLOURS[p.risk_level ?? ''] ?? 'var(--text-muted)' }}
              >
                {p.risk_level ?? '—'}
              </span>
              {p.target_tool && (
                <span className="proposal-tool">{p.target_tool}</span>
              )}
              <button
                className="btn-approve"
                onClick={(e) => {
                  e.stopPropagation()
                  void proposals.approve(p)
                }}
                disabled={isLoading}
              >
                {t('assistant.run')}
              </button>
              <button
                className="btn-reject"
                onClick={(e) => {
                  e.stopPropagation()
                  proposals.reject(p)
                }}
                title={t('common.reject')}
                aria-label={t('common.reject')}
              >
                ✕
              </button>
              <button
                className="btn-copy"
                onClick={(e) => {
                  e.stopPropagation()
                  proposals.copy(p)
                }}
                title={t('common.copy')}
                aria-label={t('common.copy')}
              >
                ⎘
              </button>
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}
