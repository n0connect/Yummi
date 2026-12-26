import { createElement, type ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { createAppQueryClient } from '../../shared/api/queryClient'
import { useGatewayRules, useEgressMode, setEgressMode } from './useGatewayData'

function createWrapper() {
  const client = createAppQueryClient()
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children)
  }
}

describe('useGatewayRules', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async () =>
      new Response(JSON.stringify({ rules: [{ id: 'r1', action: 'allow', network: '10.0.0.5/32', description: '[manual] test', expires_at: 9999, source: 'manual' }], status: 'connected' }), { status: 200 })
    ))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('fetches and returns rules', async () => {
    const { result } = renderHook(() => useGatewayRules(), { wrapper: createWrapper() })
    await waitFor(() => expect(result.current.rules.length).toBe(1))
    expect(result.current.rules[0].source).toBe('manual')
  })

  it('marks status disconnected on fetch failure', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('gateway down') }))
    const { result } = renderHook(() => useGatewayRules(), { wrapper: createWrapper() })
    await waitFor(() => expect(result.current.status).toBe('disconnected'))
    expect(result.current.rules).toEqual([])
  })
})

describe('useEgressMode', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async (url: string | URL | Request) => {
      const urlStr = String(url)
      if (urlStr.includes('/api/v1/gateway/egress-mode')) {
        return new Response(JSON.stringify({ mode: 'block_except_rules', status: 'connected' }), { status: 200 })
      }
      return new Response('{}', { status: 200 })
    }))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('fetches and returns the 4-mode egress state', async () => {
    const { result } = renderHook(() => useEgressMode(), { wrapper: createWrapper() })
    await waitFor(() => expect(result.current.mode).toBe('block_except_rules'))
    expect(result.current.status).toBe('connected')
  })

  it('sends POST request when setEgressMode is invoked', async () => {
    const fetchMock = vi.fn(async () => new Response('{}', { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    await setEgressMode('block_all')
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/api/v1/gateway/egress-mode'),
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ mode: 'block_all' })
      })
    )
  })
})
