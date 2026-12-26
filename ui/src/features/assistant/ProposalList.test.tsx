import http from 'node:http'
import type { AddressInfo } from 'node:net'
import { act, fireEvent, render, renderHook, screen } from '@testing-library/react'
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ChatProposal } from '../../entities/types'

let server: http.Server
let origin: string
const approveCalls: Array<{ session_id?: string; proposal_id?: string }> = []

beforeAll(async () => {
  server = http.createServer((req, res) => {
    const chunks: Buffer[] = []
    req.on('data', chunk => chunks.push(chunk as Buffer))
    req.on('end', () => {
      if (req.method === 'POST' && req.url === '/api/v1/chat/approve') {
        approveCalls.push(JSON.parse(Buffer.concat(chunks).toString('utf8')))
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ reply: 'ok', data: {} }))
        return
      }
      res.writeHead(404)
      res.end('{}')
    })
  })
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
  const { port } = server.address() as AddressInfo
  origin = `http://127.0.0.1:${port}`
})

afterAll(async () => {
  await new Promise<void>(resolve => server.close(() => resolve()))
})

beforeEach(() => {
  approveCalls.length = 0
  vi.resetModules()
  vi.stubEnv('VITE_YUMMI_API_ORIGIN', origin)
})

describe('B1 proposal approval boundary', () => {
  it('never auto-calls /api/v1/chat/approve when a proposal arrives; only explicit operator click does', async () => {
    const { useProposals } = await import('./useProposals')
    const destructive: ChatProposal = {
      id: 'prop-destructive-1',
      command: 'rm -rf /srv/data',
      rationale: 'cleanup',
      risk_level: 'critical',
      requires_approval: true,
      force_approval_reason: 'destructive pattern detected: recursive delete',
    }

    const { result } = renderHook(() =>
      useProposals({
        sessionID: 'sess-1',
        isCurrent: () => true,
        append: () => {},
        isLoading: false,
        setIsLoading: () => {},
        focusInput: () => {},
      })
    )

    act(() => {
      result.current.show([destructive])
    })

    // Allow microtasks / effects to flush.
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 40))
    })
    expect(approveCalls).toEqual([])

    // Explicit operator approval calls /api/v1/chat/approve once.
    await act(async () => {
      await result.current.approve(destructive)
    })
    expect(approveCalls).toEqual([{ session_id: 'sess-1', proposal_id: 'prop-destructive-1' }])
  })

  it('displays force_approval_reason on the proposal card', async () => {
    const { ProposalList } = await import('./ProposalList')
    const proposal: ChatProposal = {
      id: 'prop-force-1',
      command: 'rm -rf /srv/data',
      rationale: 'cleanup',
      risk_level: 'critical',
      requires_approval: true,
      force_approval_reason: 'destructive pattern detected: recursive delete',
    }
    const proposals = {
      items: [proposal],
      selected: 0,
      select: () => {},
      move: () => {},
      reset: () => {},
      show: () => {},
      approve: async () => {},
      reject: () => {},
      copy: () => {},
    }

    render(<ProposalList proposals={proposals} isLoading={false} />)
    expect(screen.getByText(/destructive pattern detected: recursive delete/)).toBeTruthy()
    expect(screen.getByText(/rm -rf \/srv\/data/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Çalıştır|Run/ }))
  })
})
