import { useId } from 'react'
import { t } from '../../shared/i18n/strings'

// Mirrors orchestrator/internal/agent.ApprovalMode — exactly two modes.
export type ApprovalMode = 'ask_permission' | 'auto'

const APPROVAL_MODES: readonly ApprovalMode[] = ['ask_permission', 'auto']

const MODE_LABEL: Record<ApprovalMode, string> = {
  ask_permission: t('contextBar.mode.ask_permission'),
  auto: t('contextBar.mode.auto'),
}

/** Whether commands wait for the operator, and what it means that none does in auto mode. */
export function ApprovalModeSelect({ mode, onChange }: {
  mode: ApprovalMode
  onChange: (mode: ApprovalMode) => void
}): JSX.Element {
  const id = useId()
  return (
    <>
      <span className="ctx-chip ctx-chip-mode">
        {/* The options name themselves; the label is for screen readers. */}
        <label className="sr-only" htmlFor={id}>{t('contextBar.permissionLabel')}</label>
        <select
          id={id}
          name="approval_mode"
          className="ctx-mode-select ctx-value"
          value={mode}
          onChange={(e) => onChange(e.target.value as ApprovalMode)}
        >
          {APPROVAL_MODES.map((m) => (
            <option key={m} value={m}>{MODE_LABEL[m]}</option>
          ))}
        </select>
      </span>
      {mode === 'auto' && <span className="ctx-label">{t('contextBar.autoHint')}</span>}
    </>
  )
}
