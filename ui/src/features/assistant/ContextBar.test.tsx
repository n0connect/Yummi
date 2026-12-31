import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { t } from '../../shared/i18n/strings'
import { ApprovalModeSelect, type ApprovalMode } from './ApprovalModeSelect'
import { ContextBar } from './ContextBar'

describe('ContextBar', () => {
  it('renders a labeled native select for approval mode and emits changes', () => {
    const changes: ApprovalMode[] = []
    render(<ApprovalModeSelect mode="ask_permission" onChange={(m) => changes.push(m)} />)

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
      />
    )

    expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('0')
    expect(container.textContent).toContain('~0 / 32k')

    rerender(
      <ContextBar
        charCount={4000}
        contextWindow={1_000_000}
      />
    )
    expect(container.textContent).toContain('~1.0k / 1M')

    rerender(
      <ContextBar
        charCount={500_000}
        contextWindow={8192}
      />
    )

    expect(screen.getByRole('progressbar').getAttribute('aria-valuenow')).toBe('100')
  })

  it('shows the count of the model without the estimate mark', () => {
    const { container } = render(
      <ContextBar charCount={4} countedTokens={6200} contextWindow={32768} />
    )

    expect(container.textContent).toContain('6.2k / 32k')
    expect(container.textContent).not.toContain('~')
  })

  it('says in auto mode that nothing asks, and only there', () => {
    const select = (mode: ApprovalMode) => <ApprovalModeSelect mode={mode} onChange={() => {}} />
    const { rerender } = render(select('ask_permission'))
    expect(screen.queryByText(t('contextBar.autoHint'))).toBeNull()

    rerender(select('auto'))
    expect(screen.getByText(t('contextBar.autoHint'))).toBeTruthy()
  })

  it('displays the active backend and model on the left side when provided', () => {
    const { container } = render(
      <ContextBar
        charCount={40}
        contextWindow={32768}
        activeModel={{ backend: 'ollama', model: 'gpt-oss:20b', status: 'healthy' }}
      />
    )

    expect(container.textContent).toContain('ollama · gpt-oss:20b')
    expect(container.querySelector('.ctx-model .dot-ok')).toBeTruthy()
  })
})
