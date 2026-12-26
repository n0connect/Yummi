import { act, render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { t } from '../shared/i18n/strings'
import { App } from './App'

describe('App', () => {
  it('renders yummi header', async () => {
    render(<App />)
    expect(screen.getByText(/^YUMMI$/)).toBeTruthy()
    await act(async () => { await Promise.resolve() })
    expect(screen.getByRole('complementary')).toBeTruthy()
  })

  it('links every page from the top bar', async () => {
    render(<App />)
    const menu = screen.getByRole('navigation', { name: t('statusBar.navAriaLabel') })
    expect(within(menu).getAllByRole('link').map(link => link.getAttribute('href')))
      .toEqual(['/', '/agent-terminals', '/trace', '/terminal', '/desktop', '/logs', '/gateway', '/health'])
    await act(async () => { await Promise.resolve() })
  })
})
