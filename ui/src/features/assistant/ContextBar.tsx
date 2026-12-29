import type { ReactNode } from 'react'
import { t } from '../../shared/i18n/strings'
import { dotClass } from '../../shared/lib/statusDot'

function formatContextWindow(tokens: number): string {
  if (tokens >= 1_000_000) {
    const millions = tokens / 1_000_000
    return Number.isInteger(millions) ? `${millions}M` : `${millions.toFixed(1)}M`
  }
  if (tokens % 1024 === 0) return `${tokens / 1024}k`
  if (tokens >= 1000) return `${Math.round(tokens / 1000)}k`
  return String(tokens)
}

type ActiveModelInfo = {
  backend?: string
  model?: string
  status?: string
}

type Props = {
  /** All message text concatenated (for rough token estimation). */
  charCount: number
  /** The model's own count of the conversation; without it, charCount gives an estimate. */
  countedTokens?: number | null
  /** Real resolved context window from the active backend; null when unknown. */
  contextWindow: number | null
  /** Active conductor backend/model shown on the left edge of the footer. */
  activeModel?: ActiveModelInfo | null
  /** What else belongs on the line, before the context meter. */
  children?: ReactNode
}

export function ContextBar({ charCount, countedTokens, contextWindow, activeModel, children }: Props): JSX.Element {
  // ≈4 chars per token until the model has counted (BPE average).
  const exact = countedTokens != null
  const tokens = countedTokens ?? Math.max(0, Math.round(charCount / 4))
  const amount = tokens >= 1000 ? `${(tokens / 1000).toFixed(1)}k` : String(tokens)
  const usedLabel = exact ? amount : `~${amount}`
  const knownWindow = contextWindow != null && contextWindow > 0 ? contextWindow : null
  const fillPct = knownWindow !== null ? Math.min(100, (tokens / knownWindow) * 100) : null
  const modelLabel = [activeModel?.backend, activeModel?.model].filter(Boolean).join(' · ')

  const fillColor =
    fillPct !== null && fillPct > 85 ? 'var(--red)' :
    fillPct !== null && fillPct > 65 ? 'var(--orange)' :
    'var(--accent)'

  return (
    <div className="ctx-bar">
      {modelLabel && (
        <span className="ctx-model" title={modelLabel}>
          <span className={`dot ${dotClass(activeModel?.status ?? 'unknown')}`} aria-hidden="true" />
          <span className="ctx-model-text ctx-mono">{modelLabel}</span>
        </span>
      )}
      {children}
      <div className="ctx-meter">
        <span className="ctx-chip">
          <span className="ctx-label">{t('contextBar.contextLabel')}</span>
          <span className="ctx-value ctx-mono">
            {knownWindow !== null
              ? `${usedLabel} / ${formatContextWindow(knownWindow)}`
              : usedLabel}
          </span>
        </span>
        {fillPct !== null && (
          <div
            className="ctx-track"
            title={`${t('contextBar.usageTitleBefore')}${fillPct.toFixed(0)}${t('contextBar.usageTitleAfter')}`}
            role="progressbar"
            aria-label={t('contextBar.usageBarAriaLabel')}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(fillPct)}
          >
            <div
              className="ctx-fill"
              style={{ width: `${fillPct}%`, background: fillColor }}
            />
          </div>
        )}
      </div>
    </div>
  )
}
