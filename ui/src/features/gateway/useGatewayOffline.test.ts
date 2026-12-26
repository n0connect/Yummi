import http from 'node:http'
import type { AddressInfo } from 'node:net'
import { createElement, type ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createAppQueryClient } from '../../shared/api/queryClient'

function createWrapper() {
  const client = createAppQueryClient()
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children)
  }
}

describe('B2 local polling while browser reports offline', () => {
  afterEach(() => {
    window.dispatchEvent(new Event('online'))
    vi.unstubAllEnvs()
    vi.resetModules()
  })

  it('transitions gateway status to disconnected when the local server stops after an offline event', async () => {
    const server = http.createServer((req, res) => {
      if (req.url === '/api/v1/gateway/status') {
        res.writeHead(200, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({
          status: 'connected',
          level: 1,
          rules_active: true,
          policy_kernel_consistent: true,
          enforcement_generation: 3,
        }))
        return
      }
      res.writeHead(404)
      res.end('{}')
    })
    await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve))
    const { port } = server.address() as AddressInfo

    vi.resetModules()
    vi.stubEnv('VITE_YUMMI_API_ORIGIN', `http://127.0.0.1:${port}`)
    const { useGatewayStatus } = await import('./useGatewayData')

    const { result } = renderHook(() => useGatewayStatus(), { wrapper: createWrapper() })
    await waitFor(() => expect(result.current.gateway?.status).toBe('connected'))

    // Simulate the browser losing external internet while Yummi stays local.
    act(() => {
      window.dispatchEvent(new Event('offline'))
    })

    // Shut down the local server; the next refresh/poll must observe the drop.
    await new Promise<void>(resolve => server.close(() => resolve()))

    await act(async () => {
      await result.current.refresh()
    })

    await waitFor(() => expect(result.current.gateway?.status).toBe('disconnected'), { timeout: 2000 })
  })
})
