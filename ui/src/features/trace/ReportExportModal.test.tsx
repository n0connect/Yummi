import { render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { t } from '../../shared/i18n/strings'
import { ReportExportModal } from './ReportExportModal'

describe('ReportExportModal', () => {
  it('renders report modal and loads report markdown content', async () => {
    const fakeMarkdown = '# Vulnerability Assessment Report\n\nTarget: example.com'
    vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() =>
      Promise.resolve({
        ok: true,
        text: () => Promise.resolve(fakeMarkdown)
      } as Response)
    )

    render(<ReportExportModal sessionID="s-123" onClose={() => {}} />)

    expect(screen.getByText(t('trace.reports.modalTitle'))).toBeTruthy()

    await waitFor(() => {
      expect(screen.getByText(/Vulnerability Assessment Report/)).toBeTruthy()
    })
  })

  it('calls onClose on native dialog cancel event (Escape)', () => {
    vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() =>
      Promise.resolve({ ok: true, text: () => Promise.resolve('# Report') } as Response)
    )
    const onClose = vi.fn()
    render(<ReportExportModal sessionID="s-123" onClose={onClose} />)
    const dialog = screen.getByRole('dialog')
    dialog.dispatchEvent(new Event('cancel', { bubbles: false, cancelable: true }))
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
