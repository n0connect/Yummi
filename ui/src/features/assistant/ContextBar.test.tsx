import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { t } from '../../shared/i18n/strings'
import { ContextBar, type ApprovalMode } from './ContextBar'

describe('ContextBar', () => {
  it('renders a labeled native select for approval mode and emits changes', () => {
    const changes: ApprovalMode[] = []
    render(
      <ContextBar
        charCount={4000}
        contextWindow={32768}
        approvalMode="ask_permission"
        onApprovalModeChange={(m) => changes.push(m)}
      />
    )

    const select = screen.getByRole('combobox') as HTMLSelectElement
    expect(select.tagName).toBe('SELECT')
    expect(select.value).toBe('ask_permission')
    expect(select.options.length).toBe(2)

    fireEvent.change(select, { target: { value: 'auto' } })
    expect(changes).toEqual(['auto'])
  })

  it('omits denominator and progress bar when contextWindow is unknown (never fabricates 32k)', () => {
    const { container } = render(
      <ContextBar
        charCount={4000}
        contextWindow={null}
        approvalMode="auto"
        onApprovalModeChange={() => {}}
      />
    )

    expect(screen.queryByRole('progressbar')).toBeNull()
    expect(container.textContent).toContain('~1.0k')
    expect(container.textContent).not.toContain('32k')
    expect(container.textContent).not.toContain('/')
  })

  it('caps context progress bar at 100, handles zero charCount, and formats 1M windows', () => {
    const { rerender, container } = render(
      <ContextBar
        charCount={0}
        contextWindow={32768}
        approvalMode="auto"
        onApprovalModeChange={() => {}}
      />
    )

    expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('0')
    expect(container.textContent).toContain('~0 / 32k')

    rerender(
      <ContextBar
        charCount={4000}
        contextWindow={1_000_000}
        approvalMode="auto"
        onApprovalModeChange={() => {}}
      />
    )
    expect(container.textContent).toContain('~1.0k / 1M')

    rerender(
      <ContextBar
        charCount={500_000}
        contextWindow={8192}
        approvalMode="auto"
        onApprovalModeChange={() => {}}
      />
    )

    expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('100')
  })

  it('shows the count of the model without the estimate mark', () => {
    const { container } = render(
      <ContextBar charCount={4} countedTokens={6200} contextWindow={32768}
        approvalMode="ask_permission" onApprovalModeChange={() => {}} />
    )

    expect(container.textContent).toContain('6.2k / 32k')
    expect(container.textContent).not.toContain('~')
  })

  it('says in auto mode what still asks, and only there', () => {
    const bar = (mode: ApprovalMode) => (
      <ContextBar charCount={0} contextWindow={null} approvalMode={mode} onApprovalModeChange={() => {}} />
    )
    const { rerender } = render(bar('ask_permission'))
    expect(screen.queryByText(t('contextBar.autoHint'))).toBeNull()

    rerender(bar('auto'))
    expect(screen.getByText(t('contextBar.autoHint'))).toBeTruthy()
  })
})
