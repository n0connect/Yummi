import { useEffect, useState, type KeyboardEvent } from 'react'
import type { Decision } from '../../entities/types'
import { t, type StringKey } from '../../shared/i18n/strings'
import { sanitizeOperatorText } from '../../shared/lib/operatorText'
import './DecisionCard.css'

const RISK_LABEL: Record<string, StringKey> = {
  low: 'decision.risk.low',
  medium: 'decision.risk.medium',
  high: 'decision.risk.high',
  critical: 'decision.risk.critical',
}

const KIND_TITLE: Record<Decision['kind'], StringKey> = {
  command: 'decision.kind.command',
  output_release: 'decision.kind.output_release',
  egress: 'decision.kind.egress',
  question: 'decision.kind.question',
  step_budget: 'decision.kind.step_budget',
}

const HIGH_RISK = new Set(['high', 'critical'])

// Brief arming delay applied to approval buttons whenever a card directly
// replaces another card in the dock, so a stray second click from a fast
// double-click cannot silently approve a newly surfaced command.
const REPLACEMENT_APPROVE_GUARD_MS = 450

const INVISIBLE_RE = /[\u200B-\u200F\u202A-\u202E\u2060-\u2069\uFEFF]/g

function revealInvisible(text: string): string {
  return text.replace(INVISIBLE_RE, ch => `\\u${ch.charCodeAt(0).toString(16).padStart(4, '0')}`)
}

type DecisionCardProps = {
  decision: Decision
  position?: number
  total: number
  busy: boolean
  replaced?: boolean
  onPrev?: () => void
  onNext?: () => void
  onResolve: (choice: string, reason?: string) => void | Promise<void>
  onCopy: () => void
}

/**
 * Unified operator decision card covering all five server decision kinds
 * (command, output_release, egress, question, step_budget). Renders one
 * decision at a time with a "P / N" pager, never truncates commands, and
 * disables Enter shortcuts for high/critical risk decisions.
 */
export function DecisionCard({
  decision,
  position = 1,
  total,
  busy,
  replaced = false,
  onPrev,
  onNext,
  onResolve,
  onCopy,
}: DecisionCardProps): JSX.Element {
  const [text, setText] = useState('')
  const [showRejectReason, setShowRejectReason] = useState(false)
  const [arming, setArming] = useState(replaced)

  useEffect(() => {
    if (!arming) return
    const timer = setTimeout(() => setArming(false), REPLACEMENT_APPROVE_GUARD_MS)
    return () => clearTimeout(timer)
  }, [arming])

  const approveDisabled = busy || arming
  const riskKey = (decision.risk ?? '').toLowerCase()
  const isHighRisk = HIGH_RISK.has(riskKey) || decision.kind === 'output_release' || decision.kind === 'egress'
  const choiceIDs = new Set(decision.choices.map(c => c.id))
  const hasDetails = Boolean(decision.mcp_tool || decision.mcp_args)
  const isCommandLike = decision.kind === 'command' || decision.kind === 'output_release' || decision.kind === 'egress'

  const handleCardKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // High/critical decisions (and output/egress gates) never allow an Enter
    // shortcut — the operator must explicitly focus and activate a button.
    if (e.key !== 'Enter') return
    if (isHighRisk || approveDisabled) {
      if ((e.target as HTMLElement)?.tagName !== 'BUTTON') {
        e.preventDefault()
      }
      return
    }
    if (decision.kind === 'command' && (e.target as HTMLElement)?.tagName !== 'INPUT' && (e.target as HTMLElement)?.tagName !== 'BUTTON') {
      e.preventDefault()
      void onResolve('approve')
    }
  }

  const handleReplyKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== 'Enter') return
    e.preventDefault()
    void onResolve('reply', text.trim())
    setText('')
  }

  const headline = decision.forced_reason
    ? sanitizeOperatorText(decision.forced_reason)
    : t(KIND_TITLE[decision.kind])

  const allowEgressLabel = decision.target
    ? t('decision.allowTarget').replace('{target}', decision.target)
    : t('assistant.allow')

  return (
    <div
      className={`decision-card decision-kind-${decision.kind} ${riskKey ? `decision-risk-${riskKey}` : ''}`}
      role="alert"
      tabIndex={-1}
      onKeyDown={handleCardKeyDown}
    >
      <header className="decision-head">
        <div className="decision-head-left">
          {decision.sub_task && (
            <span className="decision-subtask-badge">{t('taskTracker.subTaskBadge')}</span>
          )}
          {riskKey && (
            <span className={`decision-risk-badge decision-risk-badge-${riskKey}`}>
              {RISK_LABEL[riskKey] ? t(RISK_LABEL[riskKey]) : riskKey.toUpperCase()}
            </span>
          )}
          <span className="decision-title">{headline}</span>
        </div>
        {total > 1 && (
          <div className="decision-pager">
            {onPrev && (
              <button
                type="button"
                className="decision-pager-btn"
                aria-label={t('decision.prev')}
                disabled={busy || position <= 1}
                onClick={onPrev}
              >
                <span aria-hidden="true">‹</span>
              </button>
            )}
            <span className="decision-counter" aria-label={`${position} / ${total}`}>
              {position} / {total}
            </span>
            {onNext && (
              <button
                type="button"
                className="decision-pager-btn"
                aria-label={t('decision.next')}
                disabled={busy || position >= total}
                onClick={onNext}
              >
                <span aria-hidden="true">›</span>
              </button>
            )}
          </div>
        )}
      </header>

      {decision.kind === 'egress' && decision.target && (
        <div className="decision-target-row">
          <span className="decision-meta-label">{t('decision.targetLabel')}</span>
          <code className="decision-target">{decision.target}</code>
        </div>
      )}

      {isCommandLike ? (
        <code className="decision-command">$ {revealInvisible(decision.subject)}</code>
      ) : (
        <p className="decision-prompt">
          {sanitizeOperatorText(decision.subject, t('taskTracker.defaultQuestion'))}
        </p>
      )}

      {decision.reason && decision.kind !== 'output_release' && (
        <p className="decision-reason">
          <span className="decision-meta-label">{t('decision.reasonPrefix')}</span>{' '}
          {sanitizeOperatorText(decision.reason)}
        </p>
      )}

      {decision.kind === 'egress' && (
        <p className="decision-hint">{t('assistant.egressHint')}</p>
      )}

      {decision.kind === 'output_release' && (() => {
        const threatRules = decision.threat_rules?.length
          ? decision.threat_rules
          : decision.threat_rule
            ? [decision.threat_rule]
            : []
        return (
          <>
            {(threatRules.length > 0 || decision.preview_truncated) && (
              <div className="decision-threat-meta">
                {threatRules.length > 0 && (
                  <span className="decision-threat-rule">
                    {t('decision.ruleLabel')}{' '}
                    {threatRules.map((rule, idx) => (
                      <span key={rule}>
                        {idx > 0 ? ', ' : ''}
                        <code>{rule}</code>
                      </span>
                    ))}
                  </span>
                )}
                {decision.preview_truncated && (
                  <span className="decision-threat-truncated">{t('decision.previewTruncated')}</span>
                )}
              </div>
            )}
            {decision.output_preview && (
              <pre className="decision-preview" aria-label={t('decision.previewLabel')}>
                {decision.output_preview}
              </pre>
            )}
          </>
        )
      })()}

      {decision.kind === 'step_budget' && (
        <div className="decision-budget-quick" role="group" aria-label={t('taskTracker.stepBudgetQuickReplyLabel')}>
          {(['grant_10', 'grant_20', 'grant_30'] as const)
            .filter(id => choiceIDs.has(id))
            .map(id => (
              <button
                key={id}
                type="button"
                className="decision-btn decision-btn-budget"
                disabled={approveDisabled}
                onClick={() => void onResolve(id)}
              >
                +{id.replace('grant_', '')}
              </button>
            ))}
        </div>
      )}

      {(decision.kind === 'question' || decision.kind === 'step_budget') && (
        <input
          className="decision-input"
          value={text}
          disabled={busy}
          onChange={e => setText(e.target.value)}
          onKeyDown={handleReplyKeyDown}
          placeholder={
            decision.kind === 'step_budget'
              ? t('taskTracker.resumeStepBudgetPlaceholder')
              : t('taskTracker.resumeReplyPlaceholder')
          }
          aria-label={
            decision.kind === 'step_budget'
              ? t('taskTracker.resumeStepBudgetPlaceholder')
              : t('taskTracker.resumeReplyPlaceholder')
          }
        />
      )}

      {isCommandLike && showRejectReason && (
        <input
          className="decision-input"
          value={text}
          disabled={busy}
          onChange={e => setText(e.target.value)}
          onKeyDown={e => {
            if (e.key === 'Enter') {
              e.preventDefault()
              if (!isHighRisk) return
            }
          }}
          placeholder={t('decision.rejectReasonPlaceholder')}
          aria-label={t('decision.rejectReasonPlaceholder')}
        />
      )}

      <footer className="decision-footer">
        <div className="decision-actions">
          {decision.kind === 'command' && (
            <>
              <button
                type="button"
                className="decision-btn decision-btn-primary"
                disabled={approveDisabled}
                onClick={() => void onResolve('approve')}
              >
                {t('decision.run')}
              </button>
              <button
                type="button"
                className="decision-btn decision-btn-danger"
                disabled={busy}
                onClick={() => void onResolve('deny', text)}
              >
                {t('decision.deny')}
              </button>
              {choiceIDs.has('approve_auto') && (
                <button
                  type="button"
                  className="decision-btn decision-btn-secondary"
                  disabled={approveDisabled}
                  onClick={() => void onResolve('approve_auto')}
                >
                  {t('decision.approveAutoRest')}
                </button>
              )}
            </>
          )}

          {decision.kind === 'output_release' && (
            <>
              <button
                type="button"
                className="decision-btn decision-btn-primary"
                disabled={approveDisabled}
                onClick={() => void onResolve('approve')}
              >
                {t('decision.showOutput')}
              </button>
              <button
                type="button"
                className="decision-btn decision-btn-danger"
                disabled={busy}
                onClick={() => void onResolve('deny', text)}
              >
                {t('decision.keepOutput')}
              </button>
            </>
          )}

          {decision.kind === 'egress' && (
            <>
              <button
                type="button"
                className="decision-btn decision-btn-primary"
                disabled={approveDisabled}
                onClick={() => void onResolve('approve')}
              >
                {allowEgressLabel}
              </button>
              <button
                type="button"
                className="decision-btn decision-btn-danger"
                disabled={busy}
                onClick={() => void onResolve('deny', text)}
              >
                {t('decision.deny')}
              </button>
            </>
          )}

          {(decision.kind === 'question' || decision.kind === 'step_budget') && (
            <>
              <button
                type="button"
                className="decision-btn decision-btn-primary"
                disabled={approveDisabled}
                onClick={() => {
                  void onResolve('reply', text.trim())
                  setText('')
                }}
              >
                {t('taskTracker.resume')}
              </button>
              <button
                type="button"
                className="decision-btn decision-btn-ghost"
                disabled={busy}
                onClick={() => void onResolve('stop')}
              >
                {decision.kind === 'step_budget' ? t('taskTracker.stop') : t('taskTracker.abandon')}
              </button>
            </>
          )}
        </div>

        <div className="decision-utils">
          {isCommandLike && (
            <>
              <button
                type="button"
                className="decision-link"
                disabled={busy}
                onClick={() => setShowRejectReason(v => !v)}
              >
                {t('decision.reasonPrefix').replace(/:$/, '')}
              </button>
              <span className="decision-util-sep" aria-hidden="true">·</span>
              <button
                type="button"
                className="decision-link"
                onClick={onCopy}
              >
                {t('decision.copy')}
              </button>
            </>
          )}
          {hasDetails && (
            <>
              <span className="decision-util-sep" aria-hidden="true">·</span>
              <details className="decision-details">
                <summary className="decision-link">{t('decision.detailsSummary')}</summary>
                <pre className="decision-details-body">
                  {decision.mcp_tool ? `tool: ${decision.mcp_tool}\n` : ''}
                  {decision.mcp_args ?? ''}
                </pre>
              </details>
            </>
          )}
        </div>
      </footer>
    </div>
  )
}
