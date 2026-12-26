import { useId, type ReactNode } from 'react'
import { t } from '../../shared/i18n/strings'

// Mirrors orchestrator/internal/agent.ApprovalMode — exactly two modes.
export type ApprovalMode = 'ask_permission' | 'auto'

const APPROVAL_MODES: readonly ApprovalMode[] = ['ask_permission', 'auto']

const MODE_LABEL: Record<ApprovalMode, string> = {
  ask_permission: t('contextBar.mode.ask_permission'),
  auto: t('contextBar.mode.auto'),
}

function formatContextWindow(tokens: number): string {
  if (tokens >= 1_000_000) {
    const millions = tokens / 1_000_000
    return Number.isInteger(millions) ? `${millions}M` : `${millions.toFixed(1)}M`
  }
  if (tokens % 1024 === 0) return `${tokens / 1024}k`
  if (tokens >= 1000) return `${Math.round(tokens / 1000)}k`
  return String(tokens)
}

type Props = {
  /** All message text concatenated (for rough token estimation). */
  charCount: number
  /** Real resolved context window from the active backend; null when unknown. */
  contextWindow: number | null
  messageCount: number
  approvalMode: ApprovalMode
  onApprovalModeChange: (mode: ApprovalMode) => void
  /** The web search switch, between permission mode and context. */
  webSearch?: ReactNode
  /** What else belongs on the line, after the context. */
  children?: ReactNode
}

export function ContextBar({
  charCount, contextWindow, messageCount, approvalMode, onApprovalModeChange,
  webSearch, children,
}: Props): JSX.Element {
  const modeSelectId = useId()

  // ≈4 chars per token (BPE average; good enough for a visual indicator)
  const estimatedTokens = Math.max(0, Math.round(charCount / 4))
  const usedLabel = estimatedTokens >= 1000
    ? `${(estimatedTokens / 1000).toFixed(1)}k`
    : String(estimatedTokens)
  const knownWindow = contextWindow != null && contextWindow > 0 ? contextWindow : null
  const fillPct = knownWindow !== null ? Math.min(100, (estimatedTokens / knownWindow) * 100) : null

  const fillColor =
    fillPct !== null && fillPct > 85 ? 'var(--red)' :
    fillPct !== null && fillPct > 65 ? 'var(--orange)' :
    'var(--accent)'

  return (
    <div className="ctx-bar">
      <div className="ctx-bar-left">
        <span className="ctx-chip ctx-chip-mode">
          <label className="ctx-label" htmlFor={modeSelectId}>
            {t('contextBar.permissionLabel')}
          </label>
          <select
            id={modeSelectId}
            name="approval_mode"
            className="ctx-mode-select ctx-value ctx-mono"
            value={approvalMode}
            onChange={(e) => onApprovalModeChange(e.target.value as ApprovalMode)}
          >
            {APPROVAL_MODES.map((m) => (
              <option key={m} value={m}>
                {MODE_LABEL[m]}
              </option>
            ))}
          </select>
        </span>
        {webSearch}
      </div>

      <div className="ctx-bar-right">
        <span className="ctx-chip">
          <span className="ctx-label">{t('contextBar.contextLabel')}</span>
          <span className="ctx-value ctx-mono">
            {knownWindow !== null
              ? `~${usedLabel} / ${formatContextWindow(knownWindow)}`
              : `~${usedLabel}`}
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
        <span className="ctx-dot">·</span>
        <span className="ctx-chip">
          <span className="ctx-label">{t('contextBar.messageLabel')}</span>
          <span className="ctx-value ctx-mono">{messageCount}</span>
        </span>
        {children}
      </div>
    </div>
  )
}
