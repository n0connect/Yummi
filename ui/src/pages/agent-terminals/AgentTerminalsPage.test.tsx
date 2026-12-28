import http from 'node:http'
import type { AddressInfo } from 'node:net'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterAll, beforeAll, beforeEach, describe, expect, it } from 'vitest'
import { t } from '../../shared/i18n/strings'

const SESSION = { id: 'msf-exploit', windows: '1w', size: '200x50', created: 'Sat Dec 26 22:06:37 2026' }
const SESSION_PATH = `/api/v1/agent-terminals/${SESSION.id}`

// The page talks over real HTTP to this server, which keeps the open sessions.
describe('AgentTerminalsPage', () => {
  let server: http.Server
  let AgentTerminalsPage: () => JSX.Element
  let open: Array<typeof SESSION> = []
  let closeFails = false
  let closeRequests = 0

  beforeAll(async () => {
    server = http.createServer((req, res) => {
      const reply = (status: number, body: unknown) => {
        res.writeHead(status, { 'Content-Type': status < 400 ? 'application/json' : 'application/problem+json' })
        res.end(JSON.stringify(body))
      }
      const { pathname } = new URL(req.url ?? '/', 'http://localhost')
      if (pathname === '/api/v1/agent-terminals') return reply(200, { terminals: open })
      if (pathname !== SESSION_PATH) return reply(404, {})
      if (req.method !== 'DELETE') {
        return reply(200, { id: SESSION.id, output: 'msf6 > exploit\n[*] Started handler\n', flagged: false })
      }
      closeRequests += 1
      if (closeFails) {
        return reply(502, {
          type: 'about:blank', title: 'The terminal request failed.', status: 502, code: 'OR-SBX-005'
        })
      }
      open = open.filter(session => session.id !== SESSION.id)
      return reply(200, { id: SESSION.id, closed: true })
    })
    await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
    // runtime.ts reads the origin once, when it is first imported.
    import.meta.env.VITE_YUMMI_API_ORIGIN = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
    AgentTerminalsPage = (await import('./AgentTerminalsPage')).AgentTerminalsPage
  })

  afterAll(async () => {
    server.closeAllConnections()
    await new Promise<void>(resolve => server.close(() => resolve()))
  })

  beforeEach(() => {
    open = [SESSION]
    closeFails = false
    closeRequests = 0
  })

  function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={client}><AgentTerminalsPage /></QueryClientProvider>)
  }

  it('renders a clear read-only empty state when no agent sessions are open', async () => {
    open = []
    renderPage()
    expect(await screen.findByText(t('agentTerm.empty'))).toBeTruthy()
    expect(screen.getByText(t('agentTerm.readOnlyNote'))).toBeTruthy()
  })

  it('shows the session as read-only and warns on typing, but not on a copy shortcut', async () => {
    renderPage()
    expect(await screen.findByRole('button', { name: /msf-exploit/i })).toBeTruthy()
    expect(screen.getByText('200x50 · 22:06:37')).toBeTruthy()
    expect(screen.getByText(t('agentTerm.readOnlyBadge'))).toBeTruthy()
    expect(screen.getByRole('button', { name: t('agentTerm.following') })).toBeTruthy()

    const stage = document.querySelector('.agent-terminals-stage') as HTMLElement
    fireEvent.keyDown(stage, { key: 'c', ctrlKey: true })
    expect(screen.queryByText(t('agentTerm.readOnlyKeyHint'))).toBeNull()
    fireEvent.keyDown(stage, { key: 'l' })
    expect(await screen.findByText(t('agentTerm.readOnlyKeyHint'))).toBeTruthy()
  })

  it('closes a session only on the second click', async () => {
    renderPage()
    const close = await screen.findByRole('button', { name: t('agentTerm.close') })
    fireEvent.click(close)
    expect(screen.getByText(t('agentTerm.confirmCloseShort'))).toBeTruthy()
    expect(closeRequests).toBe(0)

    fireEvent.click(close)
    expect(await screen.findByText(t('agentTerm.empty'))).toBeTruthy()
    expect(closeRequests).toBe(1)
  })

  it('keeps the session and says so when closing fails', async () => {
    closeFails = true
    renderPage()
    const close = await screen.findByRole('button', { name: t('agentTerm.close') })
    fireEvent.click(close)
    fireEvent.click(close)
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain(t('agentTerm.closeError')))
    expect(screen.getByRole('button', { name: /msf-exploit/i })).toBeTruthy()
  })
})
